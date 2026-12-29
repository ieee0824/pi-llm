//! Direct-cable, RAM-only Qwen4 transport. The signed EFI pins every
//! 64 MiB page by digest. No uploaded data is executable or parsed as a
//! GGUF header. Chunks become visible only after the full digest matches.
use crate::{
    io::{Deadline, Link},
    memory::Pages,
    Check,
};
use alloc::{format, string::String, vec::Vec};
use core::fmt::Write;
use pillm_nuc::{
    panel::micro,
    qwen4::{self, Question, Runtime, Source, CHUNK, COUNT, TOTAL},
};
use sha2::{Digest, Sha256};
use uefi::boot::AllocateType;

const FRAME: usize = 4 << 20;
const MANIFEST: &[u8; COUNT * 32] = include_bytes!("qwen4/pages.sha256");

#[derive(Default)]
pub(crate) struct Session {
    chunks: Vec<Pages>,
    runtime: Option<Runtime>,
    checked: bool,
    failed: bool,
}

struct Resident<'a>(&'a [Pages]);
impl Source for Resident<'_> {
    fn span(&self, offset: usize) -> Option<&[u8]> {
        self.0
            .get(offset / CHUNK)?
            .read_only()
            .get(offset % CHUNK..)
    }
}

impl Session {
    pub(crate) fn active(&self) -> bool {
        self.failed || !self.chunks.is_empty()
    }

    pub(crate) fn command(&mut self, link: &mut impl Link, cmd: &str) -> Check<()> {
        if cmd == "STATUS" {
            let n = self.chunks.len();
            return link.send(&format!(
                "Q4 STATUS 1 {} {n} {COUNT} {} {TOTAL} {} {}",
                u8::from(qwen4::wide_available()),
                (n * CHUNK).min(TOTAL),
                u8::from(self.checked),
                u8::from(self.failed)
            ));
        }
        if cmd == "MEMORY" {
            // Snapshot while idle, outside the timed forward path and CPU
            // state guard. Firmware pools may stay allocated across asks.
            use uefi::{
                boot::{self, MemoryType},
                mem::memory_map::MemoryMap,
            };
            let Ok(map) = boot::memory_map(MemoryType::LOADER_DATA) else {
                return link.send("ERROR Q4 memory map");
            };
            let mut free = 0u64;
            let mut largest = 0u64;
            for e in map.entries().filter(|e| e.ty == MemoryType::CONVENTIONAL) {
                let bytes = e.page_count * 4096;
                free += bytes;
                largest = largest.max(bytes);
            }
            drop(map);
            let n = self.chunks.len();
            let pages: usize = self
                .chunks
                .iter()
                .map(|p| p.read_only().len().div_ceil(4096))
                .sum();
            let runtime = u8::from(self.runtime.is_some());
            return link.send(&format!(
                "Q4 MEMORY {n} {} {runtime} {free} {largest}",
                pages * 4096
            ));
        }
        if self.failed {
            return link.send("ERROR Q4 halted");
        }
        if cmd == "CHECK" {
            let before = micro::state()?;
            self.failed = true;
            let wide = qwen4::wide_available();
            let checked = qwen4::check(wide)?;
            if micro::state()? != before || checked != 80 {
                return Err("Q4 self check");
            }
            self.checked = true;
            self.failed = false;
            return link.send(&format!("Q4 CHECK {checked} {}", u8::from(wide)));
        }
        if !self.checked {
            return link.send("ERROR Q4 check required");
        }
        if let Some(s) = cmd.strip_prefix("PUT ") {
            return self.load(link, s);
        }
        if let Some(s) = cmd.strip_prefix("ASK ") {
            if self.chunks.len() != COUNT {
                return link.send("ERROR Q4 incomplete");
            }
            let Some(q) = Question::parse(s) else {
                return link.send("ERROR Q4 question");
            };
            return self.ask(link, q);
        }
        link.send("ERROR Q4 command")
    }

    fn load(&mut self, link: &mut impl Link, index: &str) -> Check<()> {
        let i = self.chunks.len();
        let Some(len) = qwen4::page_len(i) else {
            return link.send("ERROR Q4 complete");
        };
        if index != format!("{i}") {
            return link.send("ERROR Q4 offset");
        }
        if self.chunks.try_reserve(1).is_err() {
            return link.send("ERROR Q4 reserve");
        }
        let Ok(mut page) = Pages::new(AllocateType::AnyPages, len) else {
            return link.send("ERROR Q4 memory");
        };
        link.send(&format!("Q4 SEND {i} {len}"))?;
        let mut hash = Sha256::new();
        let mut at = i * CHUNK;
        for frame in page.bytes().chunks_mut(FRAME) {
            let deadline = Deadline::new(60)?;
            let mut used = 0;
            while used < frame.len() {
                let n = link.read(&mut frame[used..], &deadline)?;
                if n == 0 {
                    return Err("short Q4 upload");
                }
                used += n;
            }
            hash.update(&*frame);
            at += frame.len();
            link.send(&format!("Q4 RECEIVED {at}"))?;
        }
        if hash.finalize()[..] != MANIFEST[i * 32..i * 32 + 32] {
            return link.send("ERROR Q4 checksum");
        }
        // On a dropped final acknowledgment STATUS reports the new index.
        self.chunks.push(page);
        link.send(&format!("Q4 STORED {i} {at}"))
    }

    fn ask(&mut self, link: &mut impl Link, q: Question) -> Check<()> {
        let before = micro::state()?;
        if self.runtime.is_none() {
            self.runtime = Some(Runtime::new(qwen4::wide_available())?);
        }
        let Some(rt) = &mut self.runtime else {
            return Err("Q4 runtime");
        };
        rt.reset();
        let mut scores = Vec::new();
        if q.scores && scores.try_reserve_exact(qwen4::VOCAB).is_err() {
            return link.send("ERROR Q4 logit memory");
        }
        let input = q.tokens.len();
        let calls = rt.vector_calls();
        link.send(&format!("Q4 START {input} {}", q.limit))?;
        let mut next = 0;
        let mut stop = false;
        let mut predicted = 0;
        for pos in 0..input + q.limit - 1 {
            let piece = q.tokens.get(pos).copied().unwrap_or(next);
            let project = pos + 1 >= input;
            // A compute or state-check failure latches. A disconnect while
            // sending a result can be recovered by starting a new question.
            self.failed = true;
            let result = rt.forward(&Resident(&self.chunks), piece, project)?;
            if micro::state()? != before {
                return Err("Q4 state");
            }
            self.failed = false;
            match result {
                None => link.send(&format!("Q4 INPUT {pos}"))?,
                Some(y) => {
                    if predicted == 0 && q.scores {
                        scores.extend_from_slice(y.logits);
                    }
                    let [a, b] = y.ids;
                    link.send(&format!(
                        "Q4 TOKEN {pos} {a} {b} {:08x} {:08x}",
                        y.logits[a as usize].to_bits(),
                        y.logits[b as usize].to_bits()
                    ))?;
                    predicted += 1;
                    next = a;
                    stop = qwen4::end_token(a);
                    if stop {
                        break;
                    }
                }
            }
        }
        link.send(&format!(
            "Q4 END {predicted} {} {}",
            u8::from(stop),
            rt.vector_calls() - calls
        ))?;
        // First-position logits are diagnostics after the timed reply.
        for (i, row) in scores.chunks(512).enumerate() {
            let mut s = String::with_capacity(4120);
            write!(s, "Q4 SCORES {} ", i * 512).map_err(|_| "score prefix")?;
            for &v in row {
                write!(s, "{:08x}", v.to_bits()).map_err(|_| "score row")?;
            }
            link.send(&s)?;
        }
        link.send("Q4 DONE")
    }
}

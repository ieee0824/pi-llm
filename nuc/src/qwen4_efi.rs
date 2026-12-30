//! Direct-cable, RAM-only Qwen4 transport. The signed EFI pins every
//! 64 MiB page by digest. No uploaded data is executable or parsed as a
//! GGUF header. Chunks become visible only after the full digest matches.
use crate::{
    io::{Deadline, Link},
    memory::Pages,
    Check,
};
use alloc::{format, string::String, vec::Vec};
use core::{cell::RefCell, fmt::Write};
use pillm_nuc::{
    panel::micro,
    qwen4::{self, Prefill, Question, Run, Runtime, Source, Stats, Template, CHUNK, COUNT, TOTAL},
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
    mode: Option<(String, usize, bool)>,
    last: Option<String>,
    phase: [[u64; 3]; 2],
    joint: [usize; 3],
    experts: [usize; 3],
    mixers: [usize; 4],
    prefix: Prefix,
    prefill: Prefill,
    groups: [usize; 2],
}

// Optional diagnostics, consumed only on the BSP. Check all expert
// choices and normalized weights, and all 248320 logits at each prediction.
#[derive(Default, Clone)]
struct Audit {
    routes: Sha256,
    scores: Sha256,
    route_count: usize,
    score_count: usize,
}

// One private entry, scoped to this immutable model and the exact run plan.
// OFF keeps the entry for paired measurements. CLEAR also releases the RAM.
#[derive(Default)]
struct Prefix {
    enabled: bool,
    cached: Option<Cached>,
    skipped: usize,
}

struct Cached {
    mode: String,
    prefill: Prefill,
    state: Template,
    audit: Audit,
}

impl Prefix {
    fn control(&mut self, command: &str) -> String {
        match command {
            "PREFIX" => {}
            "PREFIX ON" => self.enabled = true,
            "PREFIX OFF" => self.enabled = false,
            "PREFIX CLEAR" => *self = Self::default(),
            _ => return "ERROR Q4 prefix".into(),
        }
        let ready = self.cached.is_some();
        format!(
            "Q4 PREFIX {} {} {} {}",
            u8::from(self.enabled),
            u8::from(ready),
            self.skipped,
            if ready { Template::BYTES } else { 0 }
        )
    }
}

struct Resident<'a>(&'a [Pages], Option<RefCell<Audit>>);
impl Source for Resident<'_> {
    fn trace(&self, layer: usize, label: &str, v: &[f32]) {
        let Some(a) = &self.1 else { return };
        let bytes = || {
            // SAFETY: the UEFI target is little-endian x86_64. f32 has
            // no padding, and v is initialized and immutable throughout.
            unsafe {
                core::slice::from_raw_parts(v.as_ptr().cast::<u8>(), core::mem::size_of_val(v))
            }
        };
        match label {
            "ffn_moe_topk" | "ffn_moe_weights_norm" => {
                let mut a = a.borrow_mut();
                a.routes.update([layer as u8]);
                a.routes.update(bytes());
                a.route_count += 1;
            }
            "result_output" => {
                let mut a = a.borrow_mut();
                a.scores.update(bytes());
                a.score_count += 1;
            }
            _ => {}
        }
    }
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
        if cmd == "SMP" {
            return link.send("Q4 SMP 2");
        }
        if cmd == "MIXER" {
            return link.send("Q4 MIXER 1");
        }
        if cmd == "MIXER LAST" {
            if self.last.is_none() {
                return link.send("ERROR Q4 no stats");
            }
            let [a, b, c, d] = self.mixers;
            return link.send(&format!("Q4 MIXER LAST {a} {b} {c} {d}"));
        }
        if cmd == "EXPERT" {
            return link.send("Q4 EXPERT 1");
        }
        if cmd == "EXPERT LAST" {
            if self.last.is_none() {
                return link.send("ERROR Q4 no stats");
            }
            let [jobs, positions, pairs] = self.experts;
            return link.send(&format!("Q4 EXPERT LAST {jobs} {positions} {pairs}"));
        }
        if cmd == "BLOCK4" {
            return link.send("Q4 BLOCK4 1");
        }
        if cmd == "JOINT" {
            return link.send("Q4 JOINT 1");
        }
        if cmd == "JOINT LAST" {
            if self.last.is_none() {
                return link.send("ERROR Q4 no stats");
            }
            let [a, b, c] = self.joint;
            return link.send(&format!("Q4 JOINT LAST {a} {b} {c}"));
        }
        if cmd == "Q8" {
            return link.send("Q4 Q8 1");
        }
        if cmd == "PHASE" {
            if self.last.is_none() {
                return link.send("ERROR Q4 no stats");
            }
            let [[a, b, c], [d, e, f]] = self.phase;
            return link.send(&format!("Q4 PHASE {a} {b} {c} {d} {e} {f}"));
        }
        if cmd == "PACKED" {
            let (bytes, n) = self
                .runtime
                .as_ref()
                .and_then(Runtime::panel_info)
                .unwrap_or_default();
            return link.send(&format!("Q4 PACKED {bytes} {n}"));
        }
        if cmd == "PREFILL" || cmd.starts_with("PREFILL ") {
            if let Some(method) = cmd.strip_prefix("PREFILL ") {
                let Some(method) = Prefill::parse(method) else {
                    return link.send("ERROR Q4 prefill");
                };
                let (name, width, _) = self.current();
                if method != Prefill::Off
                    && (width != 4
                        || !(Run::q8_name(name) || (name == "sfast" && !method.extended())))
                {
                    return link.send("ERROR Q4 prefill");
                }
                self.prefill = method;
                self.groups = [0; 2];
                self.last = None;
            }
            return link.send(&format!(
                "Q4 PREFILL {} {} {}",
                self.prefill.name(),
                self.groups[0],
                self.groups[1]
            ));
        }
        if cmd == "PREFIX TEST" && self.chunks.is_empty() {
            let before = micro::state()?;
            self.failed = true;
            let bytes = Template::probe()?;
            if micro::state()? != before {
                return Err("Q4 template state");
            }
            self.failed = false;
            return link.send(&format!("Q4 PREFIX TEST {bytes}"));
        }
        if cmd == "PREFIX" || cmd.starts_with("PREFIX ") {
            return link.send(&self.prefix.control(cmd));
        }
        if cmd == "PACK" {
            if self.chunks.len() != COUNT {
                return link.send("ERROR Q4 incomplete");
            }
            if !qwen4::wide_available() {
                return link.send("ERROR Q4 panel CPU");
            }
            let before = micro::state()?;
            if self.runtime.is_none() {
                self.runtime = Some(Runtime::new(true)?);
            }
            let rt = self.runtime.as_mut().ok_or("Q4 runtime")?;
            let info = rt.prepare_panels(&Resident(&self.chunks, None));
            if micro::state()? != before {
                self.failed = true;
                return link.send("ERROR Q4 panel state");
            }
            return match info {
                Ok((bytes, n)) => link.send(&format!("Q4 PACK {bytes} {n}")),
                Err(_) => link.send("ERROR Q4 panel preparation"),
            };
        }
        if cmd == "LAST" {
            return link.send(self.last.as_deref().unwrap_or("ERROR Q4 no stats"));
        }
        if cmd == "MODE" {
            let (name, width, verify) = self.current();
            return link.send(&format!("Q4 MODE {name} {width} {}", u8::from(verify)));
        }
        if let Some(s) = cmd.strip_prefix("MODE ") {
            let Some((name, width, detail)) = settings(s) else {
                return link.send("ERROR Q4 config");
            };
            if detail != "0" && detail != "1" {
                return link.send("ERROR Q4 config");
            }
            if Run::expert_name(name) && !qwen4::wide_available() {
                return link.send("ERROR Q4 config");
            }
            if Run::packed_name(name)
                && self
                    .runtime
                    .as_ref()
                    .and_then(Runtime::panel_info)
                    .is_none()
            {
                return link.send("ERROR Q4 pack required");
            }
            self.mode = Some((name.into(), width, detail == "1"));
            self.prefill = Prefill::Off;
            self.groups = [0; 2];
            self.last = None;
            return link.send(&format!("Q4 MODE {name} {width} {detail}"));
        }
        if let Some(s) = cmd.strip_prefix("TEST ") {
            let Some((name, width, what)) = settings(s) else {
                return link.send("ERROR Q4 config");
            };
            let pages = what == "pages"
                && width == 4
                && (name == "experts"
                    || (matches!(name, "pall" | "pfast" | "sfast") && qwen4::wide_available()));
            let activation = what == "activation" && name == "fast" && width == 4;
            let prefill = what == "prefill"
                && width == 4
                && (Run::q8_name(name) || name == "sfast")
                && qwen4::wide_available();
            let probe_ready = width == 4
                && self.chunks.is_empty()
                && Run::q8_name(name)
                && qwen4::wide_available();
            let experts = if probe_ready && (Run::expert_name(name) || name == "tvfast") {
                match what {
                    "q8k" if name == "kp-tvfast" => Some(0),
                    "routes2" => Some(2),
                    "routes4" => Some(4),
                    _ => None,
                }
            } else {
                None
            };
            let block = matches!(what, "block4" | "blocks-pq" | "blocks-qp")
                && name == "tvfast"
                && probe_ready;
            let mixer = matches!(what, "hc-batch" | "hc-lite") && name == "tvfast" && probe_ready;
            let joint = what == "joint" && probe_ready;
            let q8 = matches!(what, "q8" | "q8bench") && probe_ready;
            let length = if what == "rows"
                || pages
                || activation
                || prefill
                || q8
                || joint
                || block
                || mixer
                || experts.is_some()
            {
                None
            } else if let Ok(len @ 0..=qwen4::MAX_CTX) = what.parse() {
                Some(len)
            } else {
                return link.send("ERROR Q4 config");
            };
            let before = micro::state()?;
            let run = match Run::new(name, width, qwen4::wide_available()) {
                Ok(r) => r,
                Err(e) => return link.send(&format!("ERROR Q4 test {e}")),
            };
            self.failed = true;
            let mut shape = [0u64; 5];
            let result = if mixer {
                qwen4::mixer_probe(&run, what == "hc-lite")
            } else if let Some(positions) = experts {
                qwen4::expert_probe(&run, positions)
            } else if block {
                let reverse = (what != "block4").then_some(what == "blocks-qp");
                qwen4::block_probe(&run, reverse, &mut shape)
            } else if joint {
                qwen4::joint_probe(&run)
            } else if q8 {
                qwen4::q8_probe(&run, what == "q8bench", &mut shape)
            } else if prefill {
                qwen4::prefill_probe(&run)
            } else if activation {
                qwen4::activation_probe(&run)
            } else if pages {
                qwen4::page_probe(&run)
            } else {
                qwen4::probe(&run, length)
            };
            let stats = run.stats();
            let ids = run.ids();
            let extra = if q8 || block {
                format!(" shape={shape:?} prep={}", run.q8_cost()[2]).replace(", ", ",")
            } else {
                String::new()
            };
            drop(run);
            if micro::state()? != before {
                return link.send("ERROR Q4 test restore");
            }
            let value = match result {
                Ok(v) => v,
                Err(e) => return link.send(&format!("ERROR Q4 test {e}")),
            };
            self.failed = false;
            return link.send(&format!(
                "Q4 TEST {name} {width} {what} {value} {}{extra}",
                describe(stats, ids, 0)
            ));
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

    fn current(&self) -> (&str, usize, bool) {
        self.mode
            .as_ref()
            .map(|(n, w, a)| (n.as_str(), *w, *a))
            .unwrap_or(("base", 1, false))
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
        self.last = None;
        let (name, width, verify) = self.mode.clone().unwrap_or(("base".into(), 1, false));
        let Some(rt) = &mut self.runtime else {
            return Err("Q4 runtime");
        };
        let mut scores = Vec::new();
        if q.scores && scores.try_reserve_exact(qwen4::VOCAB).is_err() {
            return link.send("ERROR Q4 logit memory");
        }
        let input = q.tokens.len();
        let run = match Run::new(&name, width, qwen4::wide_available()) {
            Ok(r) => r,
            Err(e) => return link.send(&format!("ERROR Q4 start {e}")),
        };
        // A later audited hit must cover the header even when the initial
        // request was not itself audited.
        self.prefix.skipped = 0;
        self.groups = [0; 2];
        let mut groups = [0usize; 2];
        let eligible = self.prefix.enabled && width == 4 && Template::eligible(&q.tokens, &run);
        let capture = eligible && self.prefix.cached.is_none();
        let mut source = Resident(&self.chunks, (verify || capture).then(RefCell::default));
        let mut skip = 0;
        if let Some(entry) = self
            .prefix
            .cached
            .as_mut()
            .filter(|e| eligible && e.mode == name && e.prefill == self.prefill)
        {
            self.failed = true;
            entry.state.restore(rt)?;
            if micro::state()? != before {
                return Err("Q4 prefix restore");
            }
            self.failed = false;
            if verify {
                source.1 = Some(RefCell::new(entry.audit.clone()));
            }
            skip = Template::POSITIONS;
        } else {
            rt.reset();
        }
        let calls = rt.vector_calls();
        link.send(&format!("Q4 START {input} {}", q.limit))?;
        let mut next = 0;
        let mut stop = false;
        let mut predicted = 0;
        // Keep the original per-position wire contract on cache hits.
        for pos in 0..skip {
            link.send(&format!("Q4 INPUT {pos}"))?;
        }
        let mut pos = skip;
        while pos < input + q.limit - 1 {
            let size = self.prefill.group(pos, input, capture);
            let end = pos + size;
            let project = pos + 1 >= input;
            // A compute or state-check failure latches. A disconnect while
            // sending a result can be recovered by starting a new question.
            self.failed = true;
            let result = if size > 1 {
                rt.prefill_with(&source, &q.tokens[pos..end], self.prefill, &run)?;
                groups[usize::from(size == 4)] += 1;
                None
            } else {
                let piece = q.tokens.get(pos).copied().unwrap_or(next);
                rt.forward_with(&source, piece, project, Some(&run))?
            };
            if micro::state()? != before {
                return Err("Q4 state");
            }
            self.failed = false;
            if pos + 1 == input {
                self.phase[0] = run.q8_cost();
            }
            match result {
                None => {
                    if capture && end == Template::POSITIONS {
                        self.failed = true;
                        let audit = source
                            .1
                            .as_ref()
                            .ok_or("Q4 missing prefix")?
                            .borrow()
                            .clone();
                        if audit.score_count != 0 || audit.route_count != 80 * Template::POSITIONS {
                            return Err("Q4 prefix audit");
                        }
                        let state = Template::capture(rt)?;
                        if micro::state()? != before {
                            return Err("Q4 prefix capture");
                        }
                        self.prefix.cached = Some(Cached {
                            mode: name.clone(),
                            prefill: self.prefill,
                            state,
                            audit,
                        });
                        if !verify {
                            source.1 = None;
                        }
                        self.failed = false;
                    }
                    for i in pos..end {
                        link.send(&format!("Q4 INPUT {i}"))?;
                    }
                }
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
            pos = end;
        }
        self.failed = true;
        run.validate()?;
        self.phase[1] = run.q8_cost();
        self.joint = run.joint_counts();
        self.experts = run.expert_counts();
        self.mixers = run.mixer_counts();
        let stats = run.stats();
        let ids = run.ids();
        drop(run);
        if micro::state()? != before {
            return Err("Q4 pool restore");
        }
        let single = rt.vector_calls() - calls;
        let count = single + stats.entered.iter().sum::<usize>();
        if width > 1
            && (stats.jobs == 0
                || stats.work[..width].contains(&0)
                || (qwen4::wide_available() && stats.entered[..width].contains(&0)))
        {
            return Err("Q4 idle worker");
        }
        let mut summary = format!("Q4 LAST {name} {width} {}", describe(stats, ids, single));
        if let Some(a) = source.1 {
            let a = a.into_inner();
            if a.score_count != predicted || a.route_count != 80 * (input + predicted - 1) {
                return Err("Q4 audit incomplete");
            }
            write!(
                summary,
                " logits={:x} routes={:x}",
                a.scores.finalize(),
                a.routes.finalize()
            )
            .map_err(|_| "Q4 audit")?;
        }
        self.last = Some(summary);
        self.prefix.skipped = skip;
        self.groups = groups;
        self.failed = false;
        link.send(&format!("Q4 END {predicted} {} {count}", u8::from(stop)))?;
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

fn settings(s: &str) -> Option<(&str, usize, &str)> {
    let mut it = s.split(' ');
    let name = it.next()?;
    let width = match it.next()? {
        "1" => 1,
        "2" => 2,
        "4" => 4,
        _ => return None,
    };
    let detail = it.next()?;
    (it.next().is_none() && Run::valid(name, width)).then_some((name, width, detail))
}

fn describe(mut s: Stats, ids: [u32; 4], serial: usize) -> String {
    // The baseline kernel increments its counter only after successful
    // state restoration. Its work predates the separate scheduler metrics.
    s.entered[0] += serial;
    s.restored[0] += serial;
    format!(
        "ids={ids:?} jobs={} work={:?} entered={:?} restored={:?} ticks={:?} total={}",
        s.jobs, s.work, s.entered, s.restored, s.ticks, s.total
    )
    .replace(", ", ",")
}

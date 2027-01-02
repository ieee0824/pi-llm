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
    qwen4::{
        self, Checkpoint, Prefill, Question, Run, Runtime, Source, Stats, Template, CHUNK, COUNT,
        TOTAL,
    },
};
use sha2::{Digest, Sha256};
use uefi::boot::AllocateType;

mod guide;

const FRAME: usize = 4 << 20;
const MANIFEST: &[u8; COUNT * 32] = include_bytes!("qwen4/pages.sha256");

// One solicited response, no pipelining or state across connections. Read
// outside the compute guard so an interrupted draft does not poison the guest.
fn offer(link: &mut impl Link, pos: usize, remaining: usize) -> Check<([u32; 3], usize)> {
    link.send(&format!("Q4 DRAFT {pos} {remaining}"))?;
    let deadline = Deadline::new(60)?;
    let mut buf = [0; 48];
    let mut used = 0;
    while used < buf.len() {
        let n = link.read(&mut buf[used..], &deadline)?;
        if n == 0 {
            break;
        }
        used += n;
        if buf[used - 1] == b'\n' {
            return core::str::from_utf8(&buf[..used - 1])
                .ok()
                .and_then(|s| qwen4::Draft::offer(s, pos, remaining))
                .ok_or("Q4 invalid offer");
        }
    }
    Err("Q4 offer frame")
}

#[derive(Default)]
pub(crate) struct Session {
    chunks: Vec<Pages>,
    runtime: Option<Runtime>,
    checked: bool,
    failed: bool,
    mode: Option<(String, usize, bool)>,
    last: Option<String>,
    phase: [[u64; 3]; 2],
    qsa: Option<u8>,
    tuning: qwen4::Tuning,
    opt_ticks: [u64; 8],
    dot_counts: [u64; 3],
    qsa_ticks: [[u64; 2]; 2],
    decode: [u64; 9],
    peak: [usize; 4],
    stream: [usize; 4],
    emit: [u64; 4],
    joint: [usize; 3],
    experts: [usize; 3],
    mixers: [usize; 4],
    prefix: Prefix,
    conversation: Option<Conversation>,
    guide: Option<guide::Guide>,
    receipt: Option<String>,
    prefill: Prefill,
    groups: [usize; 2],
    input_plan: qwen4::InputPlan,
    input_stats: [usize; 6],
    spec: u8,
    spec_last: [usize; 4],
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

// Connection-local. A scope distinguishes conversations but never authorizes
// skipping input: we always compare the actual IDs on this side.
pub(crate) struct Reservation {
    scope: [u8; 32],
    body_end: usize,
    slots: usize,
    guide: bool,
}

impl Reservation {
    fn parse(args: &str) -> Option<Self> {
        let mut args = args.split(' ');
        let scope: [u8; 32] = args.next()?.as_bytes().try_into().ok()?;
        let end = args.next()?;
        let body_end = end.parse().ok()?;
        let slots = match args.next()? {
            "1" => 1,
            "2" => 2,
            _ => return None,
        };
        let guide = match args.next() {
            None => false,
            Some("GUIDE") if body_end > 272 => true,
            _ => return None,
        };
        if args.next().is_some()
            || !scope
                .iter()
                .all(|x| x.is_ascii_digit() || matches!(*x, b'a'..=b'f'))
            || !end.as_bytes()[0].is_ascii_digit()
            || end.starts_with('0')
            || !(1..=qwen4::MAX_CTX).contains(&body_end)
        {
            return None;
        }
        Some(Self {
            scope,
            body_end,
            slots,
            guide,
        })
    }
}

#[derive(Clone, PartialEq)]
struct SessionKey {
    scope: [u8; 32],
    mode: String,
    prefill: Prefill,
    qsa: u8,
    tuning: qwen4::Tuning,
    verify: bool,
    // Reissuing PACK for a resident layout is harmless.
    layout: [usize; 6],
}

struct Point {
    state: Checkpoint,
    audit: Option<Audit>,
}

// Exactly one owner of the decoder's current KV and QSA prefix. Withdraw
// this entry before any ASK and publish its replacement only after DONE.
struct Conversation {
    key: SessionKey,
    tokens: Vec<u32>,
    points: Vec<Point>,
}

struct Report {
    lcp: usize,
    skip: usize,
    targets: [usize; 2],
    reason: &'static str,
}

impl Report {
    fn receipt(&self) -> String {
        let [a, b] = self.targets;
        let bytes = self.targets.iter().filter(|&&p| p != 0).count() * Checkpoint::BYTES;
        format!(
            "Q4 SESSION LAST {} {} {a} {b} {bytes} {}",
            self.lcp, self.skip, self.reason
        )
    }
}

impl Conversation {
    fn prepare(
        old: Option<Self>,
        key: SessionKey,
        q: &Question,
        request: &Reservation,
        report: &mut Report,
    ) -> Option<Self> {
        let targets = Checkpoint::candidates(request.body_end, request.slots);
        if targets[0] == 0 {
            report.reason = "short";
            return None;
        }
        let mut points = Vec::new();
        if let Some(mut old) = old {
            if old.key.scope != key.scope {
                report.reason = "scope";
            } else {
                report.lcp = old
                    .tokens
                    .iter()
                    .zip(&q.tokens)
                    .take_while(|(a, b)| a == b)
                    .count();
                // Monitoring changes no arithmetic. A verified prefix can
                // serve an ordinary request, never the reverse. Discard the
                // hash contexts for both slots on a downgrade.
                if old.key.verify && !key.verify {
                    old.key.verify = false;
                    for point in &mut old.points {
                        point.audit = None;
                    }
                }
                if old.key == key {
                    report.reason = "miss";
                    // Preserve the ability to build both requested checkpoints
                    // even if a prompt shrank or the client added a second slot.
                    let earlier_ready = targets[1] == 0
                        || old.points.iter().any(|p| p.state.position() == targets[1]);
                    let bound = if earlier_ready {
                        targets[0]
                    } else {
                        targets[1]
                    };
                    report.skip = old
                        .points
                        .iter()
                        .map(|p| p.state.position())
                        .find(|&pos| pos <= report.lcp && pos <= bound)
                        .unwrap_or(0);
                } else {
                    report.reason = "config";
                }
                points = old.points;
            }
        } else {
            report.reason = "cold";
        }
        let count = if targets[1] == 0 { 1 } else { 2 };
        while points.len() < count {
            let state = points
                .try_reserve_exact(1)
                .ok()
                .and_then(|_| Checkpoint::new().ok());
            let Some(state) = state else {
                report.reason = "memory";
                report.skip = 0;
                return None;
            };
            points.push(Point { state, audit: None });
        }
        report.targets = targets;
        Some(Self {
            key,
            tokens: Vec::new(),
            points,
        })
    }

    fn resume(
        &mut self,
        rt: &mut Runtime,
        q: &Question,
        report: &mut Report,
    ) -> Check<Option<Audit>> {
        let mut audit = None;
        if report.skip > 0 {
            let point = self
                .points
                .iter_mut()
                .find(|p| p.state.position() == report.skip)
                .ok_or("Q4 session missing")?;
            point.state.restore(rt, &q.tokens)?;
            if self.key.verify != point.audit.is_some() {
                return Err("Q4 session audit");
            }
            audit = point.audit.clone();
            report.reason = "hit";
            // Later positions will be overwritten. Keep earlier matched
            // positions in the required slots even when the targets moved.
            for (i, &pos) in report.targets.iter().enumerate() {
                if pos != 0 && pos <= report.skip {
                    let j = self
                        .points
                        .iter()
                        .position(|p| p.state.position() == pos)
                        .ok_or("Q4 session stale")?;
                    self.points.swap(i, j);
                }
            }
        } else {
            // The current output budget cannot bound future turns. All
            // private and public checkpoints share this indexed history.
            rt.reset_indexed();
        }
        self.points
            .truncate(if report.targets[1] == 0 { 1 } else { 2 });
        Ok(audit)
    }

    fn capture(
        &mut self,
        slot: usize,
        end: usize,
        rt: &mut Runtime,
        q: &Question,
        source: &Resident<'_>,
    ) -> Check<()> {
        let point = &mut self.points[slot];
        point.audit = source.1.as_ref().map(|a| a.borrow().clone());
        if self.key.verify != point.audit.is_some()
            || point
                .audit
                .as_ref()
                .is_some_and(|a| a.route_count != 80 * end || a.score_count != 0)
        {
            return Err("Q4 session capture audit");
        }
        point.state.capture(rt, &q.tokens, end)
    }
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

struct Progress {
    batch: usize,
    lines: String,
    sends: usize,
}

impl Progress {
    fn new(burst: bool) -> Self {
        // Longest line including LF is 15 bytes. Even an entire burst
        // fits a single Ethernet MTU and the existing 8192-byte TX ring.
        Self {
            batch: if burst { 64 } else { 1 },
            lines: String::with_capacity(64 * 16),
            sends: 0,
        }
    }

    fn send(&mut self, link: &mut impl Link, start: usize, end: usize) -> Check<()> {
        for base in (start..end).step_by(self.batch) {
            self.lines.clear();
            for i in base..(base + self.batch).min(end) {
                if i != base {
                    self.lines.push('\n');
                }
                write!(self.lines, "Q4 INPUT {i}").map_err(|_| "Q4 input progress")?;
            }
            link.send(&self.lines)?;
            self.sends += 1;
        }
        Ok(())
    }
}

impl Session {
    pub(crate) fn active(&self) -> bool {
        self.failed || !self.chunks.is_empty()
    }

    pub(crate) fn command(
        &mut self,
        link: &mut impl Link,
        cmd: &str,
        reservation: &mut Option<Reservation>,
    ) -> Check<()> {
        let pending = reservation.take();
        if cmd == "LIMITS" {
            return link.send(&format!(
                "Q4 LIMITS {} {}",
                qwen4::MAX_CTX,
                qwen4::MAX_OUTPUT
            ));
        }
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
        if cmd == "DRAFT" {
            return link.send("Q4 DRAFT 1 3");
        }
        if cmd == "DRAFT TEST" && self.chunks.is_empty() {
            let (_, n) = offer(link, 4182, 4)?;
            return link.send(&format!("Q4 DRAFT TEST {n}"));
        }
        if cmd == "SPEC LAST" {
            let [p, q, tried, accepted] = self.spec_last;
            return link.send(&format!("Q4 SPEC LAST {p} {q} {tried} {accepted}"));
        }
        if cmd == "SPEC" || cmd.starts_with("SPEC ") {
            match cmd.as_bytes() {
                b"SPEC" => (),
                [b'S', b'P', b'E', b'C', b' ', digit @ b'0'..=b'5'] => {
                    // Decode only. The prompt checkpoints contain no draft history.
                    self.spec = *digit - b'0';
                }
                _ => return link.send("ERROR Q4 spec"),
            }
            return link.send(&format!("Q4 SPEC {}", self.spec));
        }
        if cmd == "BATCH TEST" && self.chunks.is_empty() {
            if !qwen4::wide_available() || !Run::decode_supported("nt-ar-bc-du16-tvfast") {
                return link.send("ERROR Q4 config");
            }
            let before = micro::state()?;
            self.failed = true;
            let n = qwen4::input_probe()?;
            if micro::state()? != before {
                return Err("Q4 input probe restore");
            }
            self.failed = false;
            return link.send(&format!("Q4 BATCH TEST {n}"));
        }
        if cmd == "BATCH LAST" {
            if self.last.is_none() {
                return link.send("ERROR Q4 no stats");
            }
            let [eight, sixteen, sends, exact, packed, seeds] = self.input_stats;
            return link.send(&format!(
                "Q4 BATCH LAST {eight} {sixteen} {sends} {exact} {packed} {seeds}"
            ));
        }
        if let Some(params) = cmd.strip_prefix("BATCH ") {
            let Some(plan) = qwen4::InputPlan::parse(params) else {
                return link.send("ERROR Q4 batch");
            };
            if self.input_plan != plan {
                self.input_plan = plan;
                self.last = None;
                self.conversation = None;
                self.guide = None;
                self.receipt = None;
                self.prefix.cached = None;
                self.prefix.skipped = 0;
            }
            return link.send(&format!("Q4 BATCH {plan}"));
        }
        if cmd == "BATCH" {
            return link.send(&format!("Q4 BATCH {}", self.input_plan));
        }
        if cmd == "OPT LAST" {
            if self.last.is_none() {
                return link.send("ERROR Q4 no stats");
            }
            let [a, b, c, d, e, f, total, kept] = self.opt_ticks;
            return link.send(&format!(
                "Q4 OPT LAST {a} {b} {c} {d} {e} {f} {total} {kept}"
            ));
        }
        if cmd == "DOT LAST" {
            if self.last.is_none() {
                return link.send("ERROR Q4 no stats");
            }
            let [full, halves, bytes] = self.dot_counts;
            return link.send(&format!("Q4 DOT LAST {full} {halves} {bytes}"));
        }
        if cmd == "DOT" {
            return link.send(&format!("Q4 DOT {}", self.tuning.dot()));
        }
        if cmd.starts_with("OPT ") || cmd.starts_with("DOT ") {
            let (config, reply) = if let Some(value) = cmd.strip_prefix("DOT ") {
                let Some(config) = self.tuning.with_dot(value) else {
                    return link.send("ERROR Q4 dot");
                };
                (config, format!("Q4 DOT {}", config.dot()))
            } else {
                let Some(config) = qwen4::Tuning::parse(&cmd[4..]) else {
                    return link.send("ERROR Q4 opt");
                };
                (config, format!("Q4 OPT {config}"))
            };
            if config != self.tuning {
                self.tuning = config;
                self.last = None;
                self.receipt = None;
                self.conversation = None;
                self.guide = None;
            }
            return link.send(&reply);
        }
        if cmd == "OPT" {
            return link.send(&format!("Q4 OPT {}", self.tuning));
        }
        if cmd == "QSA LAST" {
            if self.last.is_none() {
                return link.send("ERROR Q4 no stats");
            }
            let [[a, b], [c, d]] = self.qsa_ticks;
            return link.send(&format!("Q4 QSA LAST {a} {b} {c} {d}"));
        }
        if cmd == "QSA" || cmd.starts_with("QSA ") {
            let current = self.qsa.unwrap_or(Run::QSA_DEFAULT);
            let flags = match cmd.as_bytes() {
                b"QSA" => current,
                [b'Q', b'S', b'A', b' ', digit @ b'0'..=b'7'] => *digit - b'0',
                _ => return link.send("ERROR Q4 qsa"),
            };
            if flags != current {
                self.qsa = Some(flags);
                self.last = None;
                self.receipt = None;
                self.conversation = None;
                self.guide = None;
            }
            return link.send(&format!("Q4 QSA {flags}"));
        }
        if cmd == "GUIDE" || cmd == "GUIDE CLEAR" {
            if cmd == "GUIDE CLEAR" {
                self.guide = None;
            }
            return link.send(&format!(
                "Q4 GUIDE 1 {} {}",
                guide::POS,
                u8::from(self.guide.is_some())
            ));
        }
        if cmd == "INDEX" {
            return link.send(&format!("Q4 INDEX 1 {}", qwen4::DENSE_CTX));
        }
        if cmd == "SESSION" {
            return link.send("Q4 SESSION 1 2");
        }
        if cmd == "SESSION LAST" {
            return link.send(self.receipt.as_deref().unwrap_or("ERROR Q4 session"));
        }
        if cmd == "SESSION CLEAR" {
            self.conversation = None;
            self.receipt = None;
            return link.send("Q4 SESSION CLEARED");
        }
        if cmd == "SESSION TEST" && self.chunks.is_empty() {
            let before = micro::state()?;
            self.failed = true;
            let bytes = Checkpoint::probe()?;
            if bytes != Checkpoint::BYTES || micro::state()? != before {
                return Err("Q4 session state");
            }
            self.failed = false;
            return link.send(&format!("Q4 SESSION TEST {bytes}"));
        }
        if cmd.starts_with("SESSION ") {
            if let Some(request) = cmd
                .strip_prefix("SESSION USE ")
                .and_then(Reservation::parse)
            {
                *reservation = Some(request);
                return link.send("Q4 SESSION READY");
            }
            return link.send("ERROR Q4 session");
        }
        if cmd == "SMP" {
            return link.send("Q4 SMP 2");
        }
        if cmd == "STREAM" {
            return link.send("Q4 STREAM 1");
        }
        if cmd == "STREAM LAST" {
            if self.last.is_none() {
                return link.send("ERROR Q4 no stats");
            }
            let [e, r, f, s] = self.stream;
            return link.send(&format!("Q4 STREAM LAST {e} {r} {f} {s}"));
        }
        if cmd == "STRIDE" {
            return link.send("Q4 STRIDE 1");
        }
        if cmd == "EMIT" {
            return link.send("Q4 EMIT 1");
        }
        if cmd == "EMIT LAST" {
            if self.last.is_none() {
                return link.send("ERROR Q4 no stats");
            }
            let [n, early, ticks, pending] = self.emit;
            return link.send(&format!("Q4 EMIT LAST {n} {early} {ticks} {pending}"));
        }
        if cmd == "LINE" {
            return link.send("Q4 LINE 1");
        }
        if cmd == "LINE INFO" {
            let n = self.runtime.as_ref().map_or(0, Runtime::line_bytes);
            return link.send(&format!("Q4 LINE INFO {n}"));
        }
        if cmd == "LINE PACK" {
            if self.chunks.len() != COUNT {
                return link.send("ERROR Q4 incomplete");
            }
            let Some(rt) = self.runtime.as_mut().filter(|rt| rt.panel_info().is_some()) else {
                return link.send("ERROR Q4 pack required");
            };
            let before = micro::state()?;
            let info = rt.prepare_line();
            if micro::state()? != before {
                self.failed = true;
                return link.send("ERROR Q4 line state");
            }
            return match info {
                Ok(n) => link.send(&format!("Q4 LINE PACK {n}")),
                Err(e) => link.send(&format!("ERROR Q4 line {e}")),
            };
        }
        if cmd == "DENSE" {
            return link.send("Q4 DENSE 1");
        }
        if cmd == "DENSE INFO" {
            let n = self.runtime.as_ref().map_or(0, Runtime::exact_size);
            return link.send(&format!("Q4 DENSE INFO {n}"));
        }
        if cmd == "DENSE PACK" {
            if self.chunks.len() != COUNT {
                return link.send("ERROR Q4 incomplete");
            }
            let Some(rt) = self.runtime.as_mut().filter(|rt| rt.panel_info().is_some()) else {
                return link.send("ERROR Q4 pack required");
            };
            let before = micro::state()?;
            let info = rt.prepare_exact();
            if micro::state()? != before {
                self.failed = true;
                return link.send("ERROR Q4 dense state");
            }
            return match info {
                Ok(n) => link.send(&format!("Q4 DENSE PACK {n}")),
                Err(e) => link.send(&format!("ERROR Q4 dense {e}")),
            };
        }
        if cmd == "STREAM INFO" {
            let (routers, experts) = self
                .runtime
                .as_ref()
                .map(Runtime::stream_info)
                .unwrap_or_default();
            return link.send(&format!("Q4 STREAM INFO {routers} {experts}"));
        }
        if matches!(cmd, "STREAM ROUTERS" | "STREAM EXPERTS") {
            if self.chunks.len() != COUNT {
                return link.send("ERROR Q4 incomplete");
            }
            let Some(rt) = self.runtime.as_mut().filter(|rt| rt.panel_info().is_some()) else {
                return link.send("ERROR Q4 pack required");
            };
            let before = micro::state()?;
            let info = rt.prepare_stream(&Resident(&self.chunks, None), cmd == "STREAM EXPERTS");
            if micro::state()? != before {
                self.failed = true;
                return link.send("ERROR Q4 stream state");
            }
            return match info {
                Ok((routers, experts)) => link.send(&format!("Q4 {cmd} {routers} {experts}")),
                Err(e) => link.send(&format!("ERROR Q4 stream {e}")),
            };
        }
        if cmd == "DECODE" {
            return link.send("Q4 DECODE 1");
        }
        if cmd == "DECODE LAST" {
            if self.last.is_none() {
                return link.send("ERROR Q4 no stats");
            }
            let [a, b, c, d, e, f, g, j, n] = self.decode;
            let [p, q, r, s] = self.peak;
            return link.send(&format!(
                "Q4 DECODE LAST {a} {b} {c} {d} {e} {f} {g} {j} {n} {p} {q} {r} {s}"
            ));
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
        if cmd == "PREFIX CLEAR" {
            self.guide = None;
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
            if Run::expert_name(name) && (!qwen4::wide_available() || !Run::decode_supported(name))
            {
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
            if Run::line_name(name) && self.runtime.as_ref().map_or(0, Runtime::line_bytes) == 0 {
                return link.send("ERROR Q4 line required");
            }
            if Run::exact_name(name) && self.runtime.as_ref().map_or(0, Runtime::exact_size) == 0 {
                return link.send("ERROR Q4 dense required");
            }
            let (router, expert) = Run::stream_requirements(name);
            if router || expert {
                let (r, e) = self
                    .runtime
                    .as_ref()
                    .map(Runtime::stream_info)
                    .unwrap_or_default();
                if (router && r == 0) || (expert && e == 0) {
                    return link.send("ERROR Q4 stream required");
                }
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
            let dot = matches!(what, "dot" | "dot-lite")
                && name == "x-tvfast"
                && self.tuning.span_probe();
            let line = (dot
                || (matches!(what, "line" | "line-lite" | "walk" | "walk-lite")
                    && (matches!(name, "co-x-tvfast" | "x-tvfast")
                        || (matches!(what, "line" | "line-lite")
                            && matches!(
                                name,
                                "q3-x-tvfast" | "q4-x-tvfast" | "qs-x-tvfast" | "qp-x-tvfast"
                            )))))
                && width == 4
                && self.chunks.is_empty()
                && qwen4::wide_available()
                && Run::decode_supported(name);
            let nt = name == "nt-x-tvfast"
                && width == 4
                && what == "0"
                && self.chunks.is_empty()
                && qwen4::wide_available()
                && Run::decode_supported(name);
            if Run::enhanced_name(name) && !line && !nt {
                return link.send("ERROR Q4 config");
            }
            let dense = matches!(what, "dense" | "dense-lite")
                && width == 4
                && self.chunks.is_empty()
                && (Run::exact_name(name) || name == "x-tvfast")
                && qwen4::wide_available()
                && Run::decode_supported(name);
            if Run::exact_name(name) && !dense {
                return link.send("ERROR Q4 config");
            }
            let use_stream = Run::stream_requirements(name) != (false, false);
            let stream = matches!(what, "stream" | "stream-lite")
                && width == 4
                && self.chunks.is_empty()
                && (use_stream || name == "x-tvfast")
                && qwen4::wide_available()
                && Run::decode_supported(name);
            if use_stream && !stream && !dense {
                return link.send("ERROR Q4 config");
            }
            let pages = what == "pages"
                && width == 4
                && (name == "experts"
                    || ((matches!(name, "pall" | "pfast" | "sfast")
                        || Run::decode_name(name)
                        || name == "kp-tvfast")
                        && qwen4::wide_available()
                        && Run::decode_supported(name)));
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
            let decode = matches!(what, "decode" | "decode-lite")
                && probe_ready
                && (Run::decode_name(name) || name == "kp-tvfast")
                && Run::decode_supported(name);
            let index_len = match what {
                "qsa" => Some(4191),
                "qsa32" => Some(qwen4::MAX_CTX),
                _ => None,
            }
            .filter(|_| name == "fast" && width == 4 && qwen4::wide_available());
            let length = if what == "rows"
                || index_len.is_some()
                || line
                || decode
                || stream
                || dense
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
            let mut run = match Run::new(name, width, qwen4::wide_available()) {
                Ok(r) => r,
                Err(e) => return link.send(&format!("ERROR Q4 test {e}")),
            };
            run.set_qsa(self.qsa.unwrap_or(Run::QSA_DEFAULT))?;
            run.tune(self.tuning);
            self.failed = true;
            let mut shape = [0u64; 5];
            let result = if let Some(len) = index_len {
                qwen4::qsa_probe(&run, len)
            } else if line {
                qwen4::line_probe(&run, what, &mut shape)
            } else if dense {
                qwen4::exact_probe(&run, what == "dense-lite")
            } else if stream {
                qwen4::stream_probe(&run, what == "stream-lite")
            } else if decode {
                qwen4::decode_probe(&run, what == "decode-lite")
            } else if mixer {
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
            let extra = if dot {
                let counts = run.dot_counts();
                format!(" shape={shape:?} prep={} dot={counts:?}", run.q8_cost()[2])
                    .replace(", ", ",")
            } else if q8 || block || line {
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
        let external = cmd.strip_prefix("DRAFT ASK ");
        if let Some(s) = external.or_else(|| cmd.strip_prefix("ASK ")) {
            if self.chunks.len() != COUNT {
                return link.send("ERROR Q4 incomplete");
            }
            let Some(q) = Question::parse(s) else {
                return link.send("ERROR Q4 question");
            };
            if pending
                .as_ref()
                .is_some_and(|r| r.body_end > q.tokens.len())
            {
                return link.send("ERROR Q4 session");
            }
            if external.is_some() && self.prefill != Prefill::Mix4 {
                return link.send("ERROR Q4 prefill");
            }
            return self.ask(link, q, pending, external.is_some());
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

    fn ask(
        &mut self,
        link: &mut impl Link,
        q: Question,
        request: Option<Reservation>,
        external: bool,
    ) -> Check<()> {
        let previous = self.conversation.take();
        // Take ownership before any decoder write. An interrupted, unrelated
        // or incompatible request must not leave a stale public K/V owner.
        let previous_guide = self.guide.take();
        self.receipt = None;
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
        self.spec_last = [0; 4];
        let speculate =
            (external || self.spec != 0) && q.limit >= 3 && self.prefill == Prefill::Mix4;
        if speculate {
            if let Err(e) = rt.prepare_spec() {
                return link.send(&format!("ERROR Q4 start {e}"));
            }
        }
        let mut draft = (speculate && !external).then(|| qwen4::Draft::new(&q.tokens));
        let mut spec_counts = [0usize; 4];
        let mut run = match Run::new(&name, width, qwen4::wide_available()) {
            Ok(r) => r,
            Err(e) => return link.send(&format!("ERROR Q4 start {e}")),
        };
        let qsa = self.qsa.unwrap_or(Run::QSA_DEFAULT);
        run.set_qsa(qsa)?;
        run.tune(self.tuning);
        // The optional wider schedule only applies to known prompt IDs on
        // the tested four-lane plan. Verification and decode remain unchanged.
        let plan = if self.prefill == Prefill::Mix4 && width == 4 && name == "nt-ar-bc-du16-tvfast"
        {
            self.input_plan
        } else {
            qwen4::InputPlan::default()
        };
        run.input_plan(plan);
        self.input_stats = [0; 6];
        if verify {
            run.monitor_guards();
        }
        let mut first = Stats::default();
        // A later audited hit must cover the header even when the initial
        // request was not itself audited.
        self.prefix.skipped = 0;
        self.groups = [0; 2];
        let mut groups = [0usize; 2];
        let eligible = request.is_none()
            && !q.needs_index()
            && self.prefix.enabled
            && width == 4
            && Template::eligible(&q.tokens, &run);
        let capture = eligible && self.prefix.cached.is_none();
        let mut source = Resident(&self.chunks, (verify || capture).then(RefCell::default));
        let mut skip = 0;
        let mut report = Report {
            lcp: 0,
            skip: 0,
            targets: [0; 2],
            reason: "unsupported",
        };
        let mut conversation = request.as_ref().and_then(|r| {
            if width != 4 || !self.prefill.name().ends_with('4') || !Run::q8_name(&name) {
                return None;
            }
            let (a, b) = rt.panel_info().unwrap_or_default();
            let (c, d) = rt.stream_info();
            let key = SessionKey {
                scope: r.scope,
                mode: name.clone(),
                prefill: self.prefill,
                qsa,
                tuning: self.tuning,
                verify,
                layout: [a, b, c, d, rt.line_bytes(), rt.exact_size()],
            };
            Conversation::prepare(previous, key, &q, r, &mut report)
        });
        let public = request
            .as_ref()
            .is_some_and(|r| r.guide && guide::matches(&q.tokens, r.body_end))
            && conversation.is_some()
            && report.targets.iter().all(|&p| p == 0 || p >= guide::POS);
        let mut saved_guide = previous_guide
            .filter(|g| public && conversation.as_ref().is_some_and(|c| g.compatible(&c.key)));
        if let Some(current) = &mut conversation {
            self.failed = true;
            if let Some(g) = saved_guide.as_mut().filter(|_| report.skip < guide::POS) {
                if let Some(audit) = g.restore(rt, &q)? {
                    source.1 = Some(RefCell::new(audit));
                }
                report.reason = "guide";
                report.skip = guide::POS;
                current
                    .points
                    .truncate(if report.targets[1] == 0 { 1 } else { 2 });
                // The earlier requested session boundary can coincide with
                // the public one. It must still have its own private slot.
                if let Some(i) = report.targets.iter().position(|&p| p == guide::POS) {
                    current.capture(i, guide::POS, rt, &q, &source)?;
                }
            } else if let Some(audit) = current.resume(rt, &q, &mut report)? {
                source.1 = Some(RefCell::new(audit));
            }
            if micro::state()? != before {
                return Err("Q4 session restore");
            }
            self.failed = false;
            skip = report.skip;
        } else if let Some(entry) = self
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
            rt.reset_for(&q);
        }
        let calls = rt.vector_calls();
        link.send(&format!("Q4 START {input} {}", q.limit))?;
        let mut next = 0;
        let mut stop = false;
        let mut predicted = 0;
        let overlap = Run::overlap_delivery(&name);
        let pending_start = link.pending_ticks();
        let mut early = 0;
        let mut emit_ticks = 0_u64;
        // Keep every per-position line, including on cache hits. Only the
        // number of synchronous TCP drains changes.
        let mut progress = Progress::new(plan.burst());
        progress.send(link, 0, skip)?;
        let mut pos = skip;
        'generate: while pos < input + q.limit - 1 {
            let size = self.prefill.input_group(pos, input, capture, plan);
            let mut end = pos + size;
            let project = pos + 1 >= input;
            if pos + 1 == input {
                run.input_plan(qwen4::InputPlan::default());
            }
            // First prediction stays scalar for exact TTFT, score diagnostics
            // and the measurement boundary. Never speculate beyond the limit.
            let remaining = q.limit - predicted;
            let (pieces, proposed) = match (&draft, self.spec) {
                _ if predicted == 0 || remaining < 2 => ([0; 3], 0),
                _ if external => offer(link, pos, remaining)?,
                (Some(_), 5) if remaining >= 4 => ([next; 3], 3),
                (Some(_), 4 | 5) => ([next; 3], 1),
                (Some(d), mode) => d.propose(mode, remaining),
                (None, _) => ([0; 3], 0),
            };
            // A compute or state-check failure latches. A disconnect while
            // sending a result can be recovered by starting a new question.
            self.failed = true;
            let one;
            let result = if proposed != 0 {
                let ids = [next, pieces[0], pieces[1], pieces[2]];
                let batch = rt.verify_with(&source, &ids[..=proposed], &run)?;
                let committed = batch.ids.len();
                if !(1..=proposed + 1).contains(&committed)
                    || committed > remaining
                    || batch.logits.len() != committed * qwen4::VOCAB
                {
                    return Err("Q4 verify length");
                }
                end = pos + committed;
                spec_counts[usize::from(proposed == 3)] += 1;
                spec_counts[2] += proposed;
                spec_counts[3] += committed - 1;
                if let Some(d) = &mut draft {
                    d.feedback(proposed, committed - 1);
                }
                for row in batch.logits.chunks_exact(qwen4::VOCAB) {
                    source.trace(40, "result_output", row);
                }
                Some(batch)
            } else if size > 1 {
                rt.prefill_with(&source, &q.tokens[pos..end], self.prefill, &run)?;
                // PREFILL reports equivalent quads for existing clients.
                // BATCH LAST reports the actual 8/16-position traversals.
                match size {
                    2 => groups[0] += 1,
                    4 | 8 | 16 => {
                        groups[1] += size / 4;
                        if size > 4 {
                            self.input_stats[usize::from(size == 16)] += 1;
                        }
                    }
                    _ => return Err("Q4 input width"),
                }
                None
            } else {
                let piece = q.tokens.get(pos).copied().unwrap_or(next);
                if let Some(y) = rt.forward_with(&source, piece, project, Some(&run))? {
                    one = [y.ids];
                    Some(qwen4::Verified {
                        ids: &one,
                        logits: y.logits,
                    })
                } else {
                    None
                }
            };
            if micro::state()? != before {
                return Err("Q4 state");
            }
            self.failed = false;
            if pos + 1 == input {
                self.phase[0] = run.q8_cost();
                self.qsa_ticks[0] = run.qsa_cost();
                self.opt_ticks = run.opt_cost();
                self.dot_counts = run.dot_counts();
                first = run.stats();
            }
            match result {
                None => {
                    if let Some(i) = report.targets.iter().position(|&p| p == end) {
                        self.failed = true;
                        conversation
                            .as_mut()
                            .ok_or("Q4 session slot")?
                            .capture(i, end, rt, &q, &source)?;
                        if micro::state()? != before {
                            return Err("Q4 session capture");
                        }
                        self.failed = false;
                    }
                    if public && end == guide::POS {
                        self.failed = true;
                        let key = &conversation.as_ref().ok_or("Q4 guide owner")?.key;
                        saved_guide = guide::Guide::capture(key, rt, &q, &source)?;
                        if micro::state()? != before {
                            return Err("Q4 guide capture");
                        }
                        self.failed = false;
                    }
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
                    progress.send(link, pos, end)?;
                }
                Some(batch) => {
                    for (pos, (&[a, b], logits)) in (pos..end).zip(
                        batch
                            .ids
                            .iter()
                            .zip(batch.logits.chunks_exact(qwen4::VOCAB)),
                    ) {
                        if predicted == 0 && q.scores {
                            scores.extend_from_slice(logits);
                        }
                        stop = qwen4::end_token(a);
                        // Keep just one ACK in flight. The final line of every
                        // question includes the previous and current drains.
                        let pipeline = overlap && !stop && predicted + 1 < q.limit;
                        let payload = format!(
                            "Q4 TOKEN {pos} {a} {b} {:08x} {:08x}",
                            logits[a as usize].to_bits(),
                            logits[b as usize].to_bits()
                        );
                        let started = emit_clock();
                        let deferred = link.token(&payload, pipeline, overlap)?;
                        emit_ticks = emit_ticks.wrapping_add(emit_clock().wrapping_sub(started));
                        if deferred && !pipeline {
                            return Err("Q4 unexpected deferred ACK");
                        }
                        early += u64::from(deferred);
                        predicted += 1;
                        next = a;
                        if stop {
                            break 'generate;
                        }
                        if let Some(d) = &mut draft {
                            d.push(a);
                        }
                    }
                }
            }
            pos = end;
        }
        self.failed = true;
        run.validate()?;
        self.phase[1] = run.q8_cost();
        self.qsa_ticks[1] = run.qsa_cost();
        for (first, total) in self.opt_ticks.iter_mut().zip(run.opt_cost()) {
            *first = total.wrapping_sub(*first);
        }
        for (first, total) in self.dot_counts.iter_mut().zip(run.dot_counts()) {
            *first = total - *first;
        }
        self.joint = run.joint_counts();
        self.experts = run.expert_counts();
        self.mixers = run.mixer_counts();
        self.stream = run.stream_counts();
        self.emit = [
            predicted as u64,
            early,
            emit_ticks,
            link.pending_ticks().wrapping_sub(pending_start),
        ];
        let stats = run.stats();
        for (target, (end, start)) in self
            .decode
            .iter_mut()
            .zip(stats.ticks.iter().zip(first.ticks))
        {
            *target = end.wrapping_sub(start);
        }
        self.decode[7] = (stats.jobs - first.jobs) as u64;
        self.decode[8] =
            (stats.entered.iter().sum::<usize>() - first.entered.iter().sum::<usize>()) as u64;
        // Whole request, not just decode. Normal runs do not instrument individual guards.
        self.input_stats[2] = progress.sends;
        self.input_stats[3..].copy_from_slice(&run.input_counts());
        self.peak = run.peak_guards();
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
        if let Some(current) = &mut conversation {
            if current
                .points
                .iter()
                .zip(report.targets)
                .any(|(p, pos)| p.state.position() != pos)
            {
                return Err("Q4 session incomplete");
            }
            current.tokens = q.tokens;
        }
        if request.is_none() {
            self.prefix.skipped = skip;
        }
        self.groups = groups;
        self.spec_last = spec_counts;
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
        link.send("Q4 DONE")?;
        self.receipt = request.map(|_| report.receipt());
        self.conversation = conversation;
        self.guide = saved_guide;
        Ok(())
    }
}

#[inline]
fn emit_clock() -> u64 {
    // SAFETY: only built for the x86-64 UEFI BSP. Same TSC as Lan.
    unsafe {
        core::arch::x86_64::_mm_lfence();
        let t = core::arch::x86_64::_rdtsc();
        core::arch::x86_64::_mm_lfence();
        t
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

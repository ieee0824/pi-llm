//! One host thread owns every OpenCL
//! object. No OpenCL calls on the three secondary CPU workers.
pub(crate) mod joint;
#[cfg(target_os = "linux")]
use super::{compare, projection::Cpu, split::first, Fixture, Inputs, COLS};
use super::{
    projection::{self, Offload, Request},
    split::Split,
    Compute, Result, ROWS,
};
use pillm_nuc::{
    model::{Format, Kernel, Options},
    panel::prepare_layout,
    Engine,
};
use sha2::{Digest, Sha256};
use std::{
    cell::{Cell, RefCell},
    rc::Rc,
    time::Instant,
};

#[cfg(target_os = "linux")]
use pillm_nuc::panel::{PoolStats, Port, VectorStats};
#[cfg(target_os = "linux")]
fn stats(pool: PoolStats, v: VectorStats) -> Result<()> {
    if pool.width != 4
        || pool.bsp_calls == 0
        || pool.rows.contains(&0)
        || v.rows != pool.rows.iter().sum::<usize>()
        || v.entered == 0
        || v.entered != v.restored
        || v.skipped != 0
    {
        return Err(format!("worker accounting: {pool:?} {v:?}"));
    }
    Ok(())
}

#[cfg(target_os = "linux")]
fn single(
    split: &mut Split,
    q: usize,
    input: &Inputs,
    w: &[u8],
    out: &mut [f32],
    reference: &[f32],
) -> Result<(u128, u64)> {
    out.fill(f32::NAN);
    // No idle CPU workers in the GPU-only arm. Both creation
    // and teardown are outside each timed micro operation.
    let cpu = if q < 4 { Some(Cpu::new()?) } else { None };
    let start = Instant::now();
    let gpu = split.run(
        q,
        input.bytes(),
        out,
        &mut |dst| cpu.as_ref().ok_or("unexpected CPU")?.compute(w, input, dst),
        false,
    )?;
    let wall = start.elapsed().as_nanos();
    if let Some(cpu) = cpu {
        let (p, v) = cpu.stats();
        stats(p, v)?;
        if v.rows != first(q) {
            return Err("CPU row count".into());
        }
    }
    compare(&reference[..out.len()], out)?;
    if wall == 0 || (q > 0) != (gpu > 0) {
        return Err("invalid timing".into());
    }
    Ok((wall, gpu))
}

#[cfg(target_os = "linux")]
fn micro(split: &mut Split, w: &[u8], fixture: &Fixture) -> Result<[u128; 5]> {
    let mut sums = [0u128; 5];
    let mut reference = vec![0.; 4 * ROWS];
    Inputs::quantize(&fixture.values)
        .ok_or("activation")?
        .reference(w, &mut reference);
    for (i, row) in reference.chunks_exact(ROWS).enumerate() {
        if projection::prediction(row) != fixture.tokens[i] {
            return Err("UEFI prediction mismatch".into());
        }
    }
    for width in 1..=4 {
        let input = Inputs::quantize(&fixture.values[..width * COLS]).ok_or("activation")?;
        let mut out = vec![0.; width * ROWS];
        let mut ns = [[0u128; 5]; 5];
        for trial in 0..=5 {
            for i in 0..5 {
                let q = (trial + i) % 5;
                let (wall, gpu) = single(split, q, &input, w, &mut out, &reference)?;
                if trial > 0 {
                    ns[q][trial - 1] = wall;
                }
                println!("MICRO task={} width={width} trial={trial} q={q} cpu={} gpu={} checked={} wall_ns={wall} gpu_ns={gpu}",
                    fixture.task,first(q),ROWS-first(q),out.len());
            }
        }
        for (q, row) in ns.iter_mut().enumerate() {
            row.sort_unstable();
            sums[q] += row[2];
            println!(
                "RANGE task={} width={width} q={q} min_ns={} median_ns={} max_ns={}",
                fixture.task, row[0], row[2], row[4]
            );
        }
    }
    Ok(sums)
}

struct Session {
    split: RefCell<Split>,
    selected: usize,
    head_addr: usize,
    audit: Cell<bool>,
    calls: Cell<usize>,
    outputs: Cell<usize>,
    checked: Cell<usize>,
}
impl Session {
    fn begin(&self, trial: usize) {
        self.audit.set(trial == 0);
        self.calls.set(0);
        self.outputs.set(0);
        self.checked.set(0);
    }

    fn counts(&self, on: bool) -> Result<(usize, usize, usize)> {
        let calls = self.calls.get();
        let checked = self.checked.get();
        let outputs = self.outputs.get();
        if on != (calls != 0)
            || calls > 16
            || outputs > calls * 4 * ROWS
            || (on && (outputs < 16 * ROWS || outputs % ROWS != 0))
            || checked != if self.audit.get() { outputs } else { 0 }
        {
            return Err(format!(
                "head accounting: calls={calls} outputs={outputs} checked={checked}"
            ));
        }
        Ok((calls, outputs, checked))
    }

    fn new(split: Split, selected: usize, w: &[u8]) -> Rc<Self> {
        Rc::new(Self {
            split: RefCell::new(split),
            selected,
            head_addr: w.as_ptr() as usize,
            audit: Cell::new(false),
            calls: Cell::new(0),
            outputs: Cell::new(0),
            checked: Cell::new(0),
        })
    }
}

impl Offload for Session {
    fn project(
        &self,
        w: &[u8],
        x: &[u8],
        out: &mut [f32],
        cpu: &mut dyn FnMut(&mut [f32]) -> std::result::Result<(), &'static str>,
    ) -> Result<()> {
        // Only the exact packed first matrix of this resident image.
        if w.as_ptr() as usize != self.head_addr || w.len() != projection::BYTES {
            return Err("different head".into());
        }
        let audit = self.audit.get();
        self.split
            .borrow_mut()
            .run(self.selected, x, out, cpu, audit)?;
        self.calls.set(self.calls.get() + 1);
        self.outputs.set(self.outputs.get() + out.len());
        if audit {
            self.checked.set(self.checked.get() + out.len());
        }
        Ok(())
    }
}

pub(super) struct Record {
    pub task: usize,
    pub signature: String,
    pub transcript: String,
    pub ttft: u128,
    pub next: u128,
}
impl Record {
    pub(super) fn inputs(&self) -> Result<usize> {
        Ok(self
            .transcript
            .lines()
            .next()
            .and_then(|s| s.strip_prefix("INPUT "))
            .ok_or("missing input")?
            .split_whitespace()
            .count())
    }
}

pub(super) fn execute(
    engine: &mut Engine,
    image: &[u8],
    case: &str,
    count: usize,
    mode: Request,
) -> Result<Record> {
    let mut fields = case.split('\t');
    let task = fields.next().ok_or("task")?;
    let digest = fields.next().ok_or("digest")?;
    let request = fields.next().ok_or("request")?;
    if fields.next().is_some() || !request.starts_with(&format!(":{count} ")) {
        return Err("case format".into());
    }
    engine.forget();
    engine.lab = Some(Box::new(mode));
    let mut transcript = String::with_capacity(10240);
    let mut token = 0;
    let mut ttft = 0;
    let mut last = 0;
    let mut end = false;
    let options = Options {
        format: Format::QW41Coder3,
        #[cfg(target_os = "linux")]
        kernel: Kernel::PiBlockGuidePool4,
        #[cfg(target_os = "macos")]
        kernel: Kernel::Pi,
    };
    let start = Instant::now();
    engine.answer(image, request, options, |s| {
        #[cfg(target_os = "macos")]
        if !s.starts_with("PROGRESS ") || s.ends_with(" 24") {
            println!("{s}");
        }
        if s.starts_with("PROGRESS ") {
            return Ok(());
        }
        if s == "DONE limit" {
            end = true;
            return Ok(());
        }
        if s.starts_with("TOKEN ") {
            last = start.elapsed().as_nanos();
            if token == 0 {
                ttft = last;
            }
            token += 1;
        } else if !s.starts_with("INPUT ") || !transcript.is_empty() {
            eprintln!("INVALID_REPLY {s}");
            return Err("engine protocol");
        }
        transcript.push_str(s);
        transcript.push('\n');
        Ok(())
    })?;
    let signature = format!("{:x}", Sha256::digest(transcript.as_bytes()));
    if !end || token != count || (count > 1 && last <= ttft) || ttft == 0 || signature != digest {
        return Err(format!(
            "task {task}: {token} predictions, observed {signature}, expected {digest}"
        ));
    }
    let s = engine.stats;
    #[cfg(target_os = "linux")]
    {
        stats(s.pool, s.avx)?;
        if s.dispatches == 0
            || s.port != Port::Zswap
            || !engine.gate_stats().starts_with("GLUSTATS wide ")
        {
            return Err(format!("unexpected baseline {s:?}"));
        }
    }
    if s.fallbacks != 0 {
        return Err("accelerator fallback".into());
    }
    Ok(Record {
        task: task.parse::<usize>().map_err(|_| "case number")?,
        signature,
        transcript,
        ttft,
        next: last - ttft,
    })
}

fn infer(
    engine: &mut Engine,
    image: &[u8],
    session: &Rc<Session>,
    mixed: bool,
    case: &str,
    trial: usize,
) -> Result<String> {
    session.begin(trial);
    let mode = Request {
        head: mixed.then(|| session.clone() as Rc<dyn Offload>),
        ..Request::default()
    };
    let Record {
        task,
        signature,
        transcript,
        ttft,
        next,
    } = execute(engine, image, case, 16, mode)?;
    let s = engine.stats;
    let (calls, outputs, checked) = session.counts(mixed)?;
    let q = if mixed { session.selected } else { 0 };
    println!("FULL task={task} trial={trial} q={q} tokens=16 ttft_ns={ttft} next_ns={next} calls={calls} outputs={outputs} checked={checked} proposed={} accepted={} overlap={} entries={} restored={} sha256={signature}",
        s.proposed,s.accepted,s.pool.overlap,s.avx.entered,s.avx.restored);
    Ok(transcript)
}

#[cfg(target_os = "macos")]
pub fn replay(gpu: &Rc<Compute>, model: Vec<u8>) -> Result<()> {
    let head = projection::weights(&model)?;
    let split = Split::new(gpu.upload(&head)?);
    drop(head);
    let mut image = vec![0; model.len()];
    prepare_layout(Format::QW41Coder3, &model, &mut image, 4)?;
    drop(model);
    let mut engine = Engine::new().ok_or("memory")?;
    let session = Session::new(split, 4, &image[64..]);
    let case = include_str!("cases.tsv")
        .lines()
        .next()
        .ok_or("missing task")?;
    infer(&mut engine, &image, &session, true, case, 0)?;
    println!("REPLAY_OK");
    Ok(())
}

// Exploratory paired runs are deliberately after the locked main experiment.
// An unsupported compiler is reported, never replaced by the portable kernel.
#[cfg(target_os = "linux")]
fn extra(
    base: &mut Split,
    w: &[u8],
    selected: usize,
    samples: [&Fixture; 2],
) -> Result<Option<Split>> {
    let device = match Compute::bytes() {
        Ok(device) => device,
        Err(e) if e.starts_with("build:") => {
            let reason: String = e
                .chars()
                .filter(|c| c.is_ascii_graphic() || *c == ' ')
                .take(512)
                .collect();
            println!("DOT_UNAVAILABLE {reason}");
            return Ok(None);
        }
        Err(e) => return Err(e),
    };
    super::probe(&device)?;
    let mut dot = Split::new(device.upload(w)?);
    for fixture in samples {
        let mut reference = vec![0.; 4 * ROWS];
        Inputs::quantize(&fixture.values)
            .ok_or("activation")?
            .reference(w, &mut reference);
        for width in 1..=4 {
            let input = Inputs::quantize(&fixture.values[..width * COLS]).ok_or("activation")?;
            let mut out = vec![0.; width * ROWS];
            for q in 1..=4 {
                if q != 4 && q != selected {
                    continue;
                }
                for trial in 0..=5 {
                    for arm in [trial % 2, 1 - trial % 2] {
                        let gpu = if arm == 0 { &mut *base } else { &mut dot };
                        let (wall, ns) = single(gpu, q, &input, w, &mut out, &reference)?;
                        println!("DOT task={} width={width} trial={trial} q={q} arm={arm} checked={} wall_ns={wall} gpu_ns={ns}",fixture.task,out.len());
                    }
                }
            }
        }
    }
    println!("DOT_OK");
    Ok(Some(dot))
}

#[cfg(target_os = "linux")]
pub fn hardware(gpu: &Rc<Compute>, model: Vec<u8>, [dev, reserve]: [Fixture; 2]) -> Result<()> {
    let format = Format::QW41Coder3;
    let gates = projection::gate_offsets(&model)?;
    let start = Instant::now();
    let mut image = vec![0; model.len()];
    prepare_layout(format, &model, &mut image, 16)?;
    drop(model);
    let w = &image[64..64 + projection::BYTES];
    println!(
        "PACK_OK bytes={} pack_us={}",
        image.len(),
        start.elapsed().as_micros()
    );
    let start = Instant::now();
    let mut split = Split::new(gpu.upload(w)?);
    println!(
        "RESIDENT bytes={} upload_us={}",
        w.len(),
        start.elapsed().as_micros()
    );
    let a = micro(&mut split, w, &dev)?;
    let selected = (1..=4).min_by_key(|&i| a[i]).unwrap();
    println!(
        "LOCK q={selected} cpu_ns={} selected_ns={}",
        a[0], a[selected]
    );
    let b = micro(&mut split, w, &reserve)?;
    println!(
        "CONFIRM q={selected} cpu_ns={} selected_ns={}",
        b[0], b[selected]
    );
    let session = Session::new(split, selected, w);
    let mut engine = Engine::new().ok_or("engine memory")?;
    engine.port(Some(Port::Zswap));
    if !engine.attention("soft") || !engine.draft_for("3 40 dep-80-70-70", format) {
        return Err("missing 3B settings".into());
    }
    println!("SETTINGS zswap pool4 soft wide 3 40 dep-80-70-70");
    let cases = include_str!("cases.tsv");
    if cases.lines().count() != 2 {
        return Err("case count".into());
    }
    for case in cases.lines() {
        for trial in 0..=3 {
            let reverse = trial == 2;
            let a = infer(&mut engine, &image, &session, reverse, case, trial)?;
            let b = infer(&mut engine, &image, &session, !reverse, case, trial)?;
            if a != b {
                return Err("CPU and GPU disagree".into());
            }
        }
    }
    println!("PRIMARY_OK");
    let dot = extra(
        &mut session.split.borrow_mut(),
        w,
        selected,
        [&dev, &reserve],
    )?;
    engine.lab = None;
    drop(session);
    let gate = super::prefill::hardware(&mut engine, &image, &gates)?;
    engine.lab = None;
    if let (Some(dot), Some(gate)) = (dot, gate) {
        joint::hardware(&mut engine, &image, &Session::new(dot, selected, w), &gate)?;
    } else {
        println!("JOINT_UNAVAILABLE");
    }
    Ok(())
}

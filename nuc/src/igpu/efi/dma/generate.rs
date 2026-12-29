//! Fixed four-column output projection. The first (stock) launch qualifies
//! the four slots and the strip. A live session keeps the same allocation,
//! never a live GGTT mapping or an outstanding command between predictions.
use super::*;
use crate::panel::{eu_head as cpu, Input, Workers};
use alloc::{boxed::Box, format, rc::Rc, vec::Vec};
use core::cell::RefCell;
use ring::head::split::Division;

#[derive(Clone, Copy, PartialEq)]
enum Mode {
    Cpu,
    Check,
    Gpu,
}
impl Mode {
    fn name(self) -> &'static str {
        match self {
            Self::Cpu => "cpu",
            Self::Check => "check",
            Self::Gpu => "gpu",
        }
    }
}

#[derive(Default)]
struct Stats {
    start: u64,
    first: u64,
    last: u64,
    tokens: usize,
    width4: usize,
    cpu: u64,
    gpu: u64,
    checked: usize,
    submits: usize,
    stage: u64,
    queue: u64,
    render: u64,
    read: u64,
    frequency: u64,
    samples: u64,
    join: u64,
}

struct Resident {
    owner: usize,
    control: Common,
    image: Image,
    session: projection::Session,
    pixels: Vec<u32>,
    previous: ring::Idle,
    state: ring::rated::State,
    log: String,
    mode: Mode,
    model: usize,
    division: Division,
    qualified: u8,
    expected: bool,
    failure: Option<&'static str>,
    stats: Stats,
}

// Only used on the BSP. The APs see the usual MatrixJob (no PCI handle
// or alias to this object). The RAM application owns the last reference.
#[derive(Clone)]
pub(crate) struct Four(Rc<RefCell<Resident>>);

impl Four {
    pub(super) fn new(
        lab: &Lab,
        session: projection::Session,
        control: Common,
        tail: u32,
    ) -> Result<Self> {
        let (owner, plan) = lab.initial.ok_or("four-device")?;
        let state = lab.state.ok_or("four-state")?;
        if state.intended(ring::rated::Level::Rated).is_none()
            || lab.previous.serial() != 1
            || lab.sharing.name() != "ratedouterx"
            || surface::reservations() != 4
            || !control.mapped
        {
            return Err("four-ownership");
        }
        let mut image = Image::from_plan(&plan, control.device)?;
        image.session_limit(336)?;
        image.sharing = lab.sharing;
        session.enable(&mut image)?;
        if image.tail != tail {
            return Err("four-tail");
        }
        // surface::run restored these pixels after the cold submission.
        let pixels = (0..BYTES / 4).map(|i| control.word(i)).collect();
        Ok(Self(Rc::new(RefCell::new(Resident {
            owner,
            control,
            image,
            session,
            pixels,
            previous: lab.previous,
            state,
            log: String::with_capacity(2048),
            mode: Mode::Cpu,
            model: 0,
            division: Division::default(),
            qualified: 0,
            expected: false,
            failure: None,
            stats: Stats::default(),
        }))))
    }

    pub(super) fn idle(&self) -> bool {
        self.0
            .try_borrow()
            .is_ok_and(|v| !v.expected && v.previous.count() == 1 && !finished())
    }

    pub(crate) fn matches(&self, file: &[u8]) -> bool {
        let r = self.0.borrow();
        file.get(64..64 + cpu::PACKED)
            .is_some_and(|p| p.as_ptr() as usize == r.model)
            && r.failure.is_none()
            && !finished()
    }

    pub(crate) fn begin(&self) {
        let mut r = self.0.borrow_mut();
        r.stats = Stats {
            start: clock(),
            ..Stats::default()
        };
    }
    pub(crate) fn emitted(&self) {
        let now = clock();
        let mut r = self.0.borrow_mut();
        let stats = &mut r.stats;
        if stats.tokens == 0 {
            stats.first = now;
        }
        stats.tokens += 1;
        stats.last = now;
    }
    pub(crate) fn expect(&self, width: usize) {
        self.0.borrow_mut().expected = width == cpu::POSITIONS;
    }
    pub(crate) fn error(&self) -> Option<&'static str> {
        let mut r = self.0.borrow_mut();
        if r.expected {
            r.failure = Some("four-skipped");
            r.expected = false;
        }
        r.failure
    }
    pub(crate) fn project(
        &self,
        workers: &Workers,
        packed: &[u8],
        inputs: &[Input],
        scores: &mut [f32],
        cpu: impl FnOnce(&mut [f32]),
    ) {
        let mut r = self.0.borrow_mut();
        if let Err(e) = r.project(workers, packed, inputs, scores, cpu) {
            r.failure = Some(e);
            scores.fill(f32::NAN);
        }
    }
}

impl Lab {
    pub fn generating(&self) -> bool {
        self.four.is_some() && super::super::can_resume()
    }

    // A mode switch invalidates the prefix and verifies the complete
    // resident image. Changes of model/layout are blocked by the transport.
    pub fn four_command(
        &self,
        engine: &mut crate::Engine,
        cmd: &str,
        packed: Option<&[u8]>,
    ) -> String {
        let Some(device) = &self.four else {
            return String::from("ERROR four-not-ready");
        };
        let mut r = device.0.borrow_mut();
        if cmd == "FOUR STATS" {
            let s = &r.stats;
            return format!("FOUR {} serial={} n={} first={} decode={} w4={} cpu={} gpu={} calls={} checked={} stage={} queue={} render={} read={} freq={} samples={} groups={} join={} error={}",
                r.mode.name(),r.previous.serial(),s.tokens,s.first.saturating_sub(s.start),s.last.saturating_sub(s.first),
                s.width4,s.cpu,s.gpu,s.submits,s.checked,s.stage,s.queue,s.render,s.read,s.frequency,s.samples,r.division.rows()/128,s.join,r.failure.unwrap_or("none"));
        }
        let (command, count) = cmd
            .rsplit_once(' ')
            .filter(|(prefix, _)| matches!(*prefix, "FOUR CHECK" | "FOUR GPU"))
            .unwrap_or((cmd, ""));
        let Some(division) = Division::parse(count) else {
            return String::from("ERROR four-division");
        };
        let mode = match command {
            "FOUR CPU" => Mode::Cpu,
            "FOUR CHECK" => Mode::Check,
            "FOUR GPU" if r.qualified & division.bit() != 0 => Mode::Gpu,
            _ => return String::from("ERROR four-mode"),
        };
        let Some(p) = packed else {
            return String::from("ERROR four-layout");
        };
        if r.failure.is_some() || r.expected || !self.generating() {
            return String::from("ERROR four-failed");
        }
        if let Err(e) = r.session.validate(p) {
            r.failure = Some(e);
            return format!("ERROR {e}");
        }
        if let Err(e) = division.install(r.division, &mut r.image) {
            r.failure = Some(e);
            return format!("ERROR {e}");
        }
        r.division = division;
        r.mode = mode;
        r.model = p.as_ptr() as usize;
        engine.four = Some(Box::new(device.clone()));
        engine.forget();
        format!("FOUR {} serial={}", mode.name(), r.previous.serial())
    }
}

impl Resident {
    fn project(
        &mut self,
        workers: &Workers,
        packed: &[u8],
        inputs: &[Input],
        scores: &mut [f32],
        cpu: impl FnOnce(&mut [f32]),
    ) -> Result<()> {
        if !core::mem::take(&mut self.expected)
            || self.model != packed.as_ptr() as usize
            || packed.len() != cpu::PACKED
            || inputs.len() != 4 * 64
            || scores.len() != 4 * cpu::ROWS
            || self.failure.is_some()
            || finished()
        {
            return Err("four-shape");
        }
        self.stats.width4 += 1;
        if self.mode == Mode::Cpu {
            let t = clock();
            cpu(scores);
            self.stats.cpu += clock().wrapping_sub(t);
            return Ok(());
        }
        if self.previous.serial() >= 0x7ff || surface::reservations() != 4 {
            return Err("four-limit");
        }
        let start = clock();
        let prefix = self.division.rows();
        if prefix == cpu::ROWS {
            self.dispatch(inputs)?;
        } else {
            let mut done = 0;
            workers.split_head(packed, inputs, scores, prefix, || {
                let result = self.dispatch(inputs);
                done = clock();
                result
            })?;
            self.stats.join += clock().wrapping_sub(done);
        }
        let read = clock();
        self.session.collect(scores, prefix)?;
        let end = clock();
        self.stats.gpu += end.wrapping_sub(start);
        self.stats.read += end.wrapping_sub(read);
        if self.mode == Mode::Check {
            self.session.untouched(prefix)?;
            let reference = self.session.reference_mut();
            let t = clock();
            cpu(reference);
            self.stats.cpu += clock().wrapping_sub(t);
            if scores
                .iter()
                .zip(reference)
                .any(|(a, b)| a.to_bits() != b.to_bits())
            {
                return Err("four-mismatch");
            }
            self.stats.checked += scores.len();
            self.qualified |= self.division.bit();
        }
        Ok(())
    }

    // This function can run concurrently with the APs. No references to
    // the public scores or to AP-owned memory are needed for the GPU.
    fn dispatch(&mut self, inputs: &[Input]) -> Result<()> {
        let start = clock();
        self.session.stage(inputs)?;
        self.stats.stage += clock().wrapping_sub(start);
        let mut trial = Trial {
            previous: self.previous,
            ..Trial::default()
        };
        trial.rate.previous = Some(self.state);
        trial.rate.level = ring::rated::Level::Rated;
        self.log.clear();
        let result = super::super::on_device(&mut self.log, "IGPU HEAD", 1, |hw, cfg, out| {
            if hw as *mut Pci as usize != self.owner {
                return Err("four-owner");
            }
            self.control.fill(&self.image);
            hw.drain()?;
            surface::run(
                hw,
                cfg,
                out,
                &self.control,
                &self.image,
                true,
                &mut trial,
                Some(&mut self.pixels),
            )
        });
        // Never return to ordinary inference, release a DMA allocation or
        // issue another command on an uncertain completion or restoration.
        if trial.pinned
            || trial.submitted && !trial.drained
            || trial.rate.target.is_some() && trial.rate.restored != Some(self.state.request)
        {
            park();
        }
        if let Err(e) = result {
            if trial.touched || trial.submitted {
                park();
            }
            return Err(e);
        }
        let Some(intended) = self.state.intended(ring::rated::Level::Rated) else {
            park();
            return Err("four-clock");
        };
        if finished()
            || trial.rate.applied != Some(intended)
            || trial.rate.restored != Some(self.state.request)
        {
            park();
            return Err("four-restore");
        }
        self.previous = ring::Idle::generated(&trial, self.image.tail).inspect_err(|_| park())?;
        let [a, b] = trial.times.ok_or("four-timestamp")?;
        let ticks = b.wrapping_sub(a);
        if ticks == 0 || ticks > 20_000_000 {
            return Err("four-duration");
        }
        self.stats.queue += trial.elapsed;
        self.stats.render += ticks;
        self.stats.submits += 1;
        self.stats.frequency += u64::from(trial.frequency[2]);
        self.stats.samples += u64::from(trial.frequency[3]);
        Ok(())
    }
}

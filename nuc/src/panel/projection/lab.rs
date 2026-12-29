//! Host-only interface for overlapping a suffix of the output matrix with
//! our unchanged CPU work queue. Coordinates are *rows*, not flat offsets.
use super::*;
use std::rc::Rc;

#[derive(Clone, Default)]
pub struct Request {
    pub head: Option<Rc<dyn Offload>>,
    pub gates: Option<Rc<dyn Prefill>>,
}

pub trait Prefill {
    fn gate(
        &self,
        packed: &[u8],
        inputs: &[u8],
        out: &mut [f32],
        up: &mut dyn FnMut(),
        reference: &mut dyn FnMut(&mut [f32]),
    ) -> Result<(), String>;
}

pub trait Offload {
    fn project(
        &self,
        packed: &[u8],
        x: &[u8],
        out: &mut [f32],
        cpu_prefix: &mut dyn FnMut(&mut [f32]) -> Result<(), &'static str>,
    ) -> Result<(), String>;
}

fn prefix(w: &Workers, packed: &[u8], x: &[Input], out: &mut [f32]) -> Result<(), &'static str> {
    let n = x.len() / GROUPS;
    if !(1..=4).contains(&n) || x.len() != n * GROUPS || packed.len() != BYTES {
        return Err("lab shape or port");
    }
    #[cfg(nuc_gpu_lab)]
    if w.trial.as_ref().map(|t| t.port) != Some(Port::Zswap) || w.pool.is_none() {
        return Err("lab port or pool");
    }
    let rows = out.len() / n;
    if rows == 0 || rows > ROWS || rows % 64 != 0 || rows * n != out.len() {
        return Err("lab CPU rows");
    }
    let job = Job {
        trial: w.trial.as_ref(),
        vectors: w.vectors.as_ref(),
        first: MatrixJob::new(&packed[..rows * 20 * GROUPS], out, rows, COLS, n, 80),
        second: None,
        inputs: x,
        split: &[],
        leading: &[],
        wide: &[],
        bytesplit: false,
        block: cfg!(nuc_gpu_lab),
        size: 80,
        rows,
        groups: GROUPS,
        next: 0.into(),
        finished: 0.into(),
    };
    w.run(&job);
    if !job.complete() || w.failures.get() != 0 {
        Err("incomplete CPU projection")
    } else {
        Ok(())
    }
}

pub(in crate::panel) fn accelerate(w: &Workers, x: &[Input], packed: &[u8], out: &mut [f32]) {
    let Some(device) = w.offload.as_ref().and_then(|r| r.head.as_ref()) else {
        unreachable!()
    };
    let mut run = |dst: &mut [f32]| prefix(w, packed, x, dst);
    if let Err(e) = device.project(packed, as_bytes(x), out, &mut run) {
        // A stale output is never a valid prediction. The engine also
        // rejects any request with a failed dispatch before sending TOKEN.
        eprintln!("OFFLOAD_ERROR {e}");
        out.fill(f32::NAN);
        w.failures.set(1);
    }
}

/// Microbenchmarks begin with the same already-rounded activations as the
/// GPU path. This pool exists only while a CPU or mixed trial is running.
#[cfg(nuc_gpu_lab)]
pub struct Cpu(Workers);

#[cfg(nuc_gpu_lab)]
impl Cpu {
    pub fn new() -> Result<Self, &'static str> {
        if !wide_available() {
            return Err("Zswap unavailable");
        }
        let mut w = Workers::new(Kernel::PiBlockGuidePool4).ok_or("pool")?;
        w.trial = Some(Trial::new(Port::Zswap, false));
        Ok(Self(w))
    }
    pub fn compute(&self, packed: &[u8], x: &Inputs, out: &mut [f32]) -> Result<(), &'static str> {
        prefix(&self.0, packed, &x.0, out)
    }
    pub fn stats(&self) -> (PoolStats, VectorStats) {
        (self.0.pool_stats(), self.0.vector_stats())
    }
}

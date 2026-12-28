//! Split *each* position at the same 64-row boundary. Combine from back
//! to front so moving one CPU prefix cannot overwrite the next one.
use super::{compare, opencl::Projection, Result, INPUT_BYTES, ROWS};

pub fn first(q: usize) -> usize {
    assert!(q <= 4);
    ROWS - ((ROWS / 64 * q + 2) / 4) * 64
}

pub fn merge(all: &mut [f32], gpu: &[f32], at: usize) {
    assert!(at > 0 && at < ROWS && all.len() % ROWS == 0);
    let tail = ROWS - at;
    assert_eq!(gpu.len(), all.len() / ROWS * tail);
    for (k, part) in gpu.chunks_exact(tail).enumerate().rev() {
        all.copy_within(k * at..(k + 1) * at, k * ROWS);
        all[k * ROWS + at..(k + 1) * ROWS].copy_from_slice(part);
    }
}

pub struct Split {
    device: Projection,
    scratch: Vec<f32>,
    audit: Vec<f32>,
}

impl Split {
    pub fn new(device: Projection) -> Self {
        Self {
            device,
            scratch: vec![0.; 4 * ROWS],
            audit: vec![0.; 4 * ROWS],
        }
    }

    pub fn run(
        &mut self,
        q: usize,
        x: &[u8],
        out: &mut [f32],
        cpu: &mut dyn FnMut(&mut [f32]) -> std::result::Result<(), &'static str>,
        verify: bool,
    ) -> Result<u64> {
        let n = x.len() / INPUT_BYTES;
        if !(1..=4).contains(&n) || x.len() != n * INPUT_BYTES || out.len() != ROWS * n || q > 4 {
            return Err("split shape".into());
        }
        let at = first(q);
        if at == ROWS {
            cpu(out)?;
            return Ok(0);
        }
        let pending = self.device.start(x, at, ROWS - at)?;
        let elapsed = if at == 0 {
            pending.finish(out)?
        } else {
            // Flush precedes the CPU job. Wait only when the prefix is ready.
            cpu(&mut out[..n * at])?;
            let dst = &mut self.scratch[..n * (ROWS - at)];
            let ns = pending.finish(dst)?;
            merge(out, dst, at);
            ns
        };
        if verify {
            let reference = &mut self.audit[..out.len()];
            cpu(reference)?;
            compare(reference, out)?;
        }
        Ok(elapsed)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn quarters_join_rows_without_crossing_positions() {
        assert_eq!(
            (0..=4).map(first).collect::<Vec<_>>(),
            [151936, 113920, 75968, 37952, 0]
        );
        for n in 1..=4 {
            for q in 1..4 {
                let at = first(q);
                let mut out = vec![f32::NAN; ROWS * n];
                let mut suffix = Vec::new();
                for k in 0..n {
                    for j in 0..at {
                        out[k * at + j] = (k * ROWS + j) as f32;
                    }
                    suffix.extend((at..ROWS).map(|j| (k * ROWS + j) as f32));
                }
                merge(&mut out, &suffix, at);
                assert!(out.iter().enumerate().all(|(i, &x)| x == i as f32));
            }
        }
    }
}

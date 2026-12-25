//! Exact per-lane top two over the regular panels of a greedy Q4 head.
//! Remainder rows stay in their original layout, including padding.
#[cfg(target_os = "none")]
use super::{active, fail, failed, hal_q_output, usb, Matrix, D, VOCAB};
use crate::net::Prediction;
const LANES: usize = 192;

fn merge<const N: usize>(data: &[f32], rows: usize) -> Result<[Prediction; N], u32> {
    assert!(rows % LANES == 0 && data.len() == (4 * N + 1) * LANES);
    let mut result = core::array::from_fn(|_| Prediction {
        best: usize::MAX,
        second: usize::MAX,
        score: f32::NEG_INFINITY,
        runner: f32::NEG_INFINITY,
    });
    if data[4 * N * LANES..].iter().any(|x| x.to_bits() != 0) {
        return Err(14);
    }
    for (a, p) in result.iter_mut().enumerate() {
        let column = &data[4 * a * LANES..];
        for i in 0..LANES {
            let first = column[LANES + i].to_bits() as usize;
            let second = column[3 * LANES + i].to_bits() as usize;
            let v = column[i];
            let w = column[2 * LANES + i];
            if first >= rows / LANES
                || second >= rows / LANES
                || first == second
                || !v.is_finite()
                || !w.is_finite()
                || v < w
                || (v == w && first > second)
            {
                return Err(14);
            }
            // SIMD lanes interleave token IDs. Match dense iteration by
            // ordering equal values on ID here, not by completion order.
            for (stripe, s) in [(first, v), (second, w)] {
                let id = stripe * LANES + i;
                if s > p.score || (s == p.score && id < p.best) {
                    p.second = p.best;
                    p.runner = p.score;
                    p.best = id;
                    p.score = s;
                } else if s > p.runner || (s == p.runner && id < p.second) {
                    p.second = id;
                    p.runner = s;
                }
            }
        }
    }
    Ok(result)
}

#[cfg(target_os = "none")]
impl Matrix<'_> {
    fn reduced<const N: usize>(self, x: &[f32], m: usize) -> Result<[Prediction; N], u32> {
        extern "C" {
            fn hal_q_rank(code: *const u8, x: *const f32, m: u32, n: u32) -> u32;
        }
        assert!(
            self.rows == VOCAB
                && self.cols == D
                && self.pitch == 768
                && m <= self.panel
                && x.len() == D * N
        );
        let e = unsafe { hal_q_rank(self.codes.as_ptr(), x.as_ptr(), m as u32, N as u32) };
        if e != 0 {
            return Err(e);
        }
        let len = (4 * N + 1) * LANES;
        let ptr = unsafe { hal_q_output(len as u32) };
        if ptr.is_null() {
            return Err(13);
        }
        // SAFETY: the HAL waits and invalidates before returning; the
        // borrowed data is fully consumed before the next submission.
        merge(unsafe { core::slice::from_raw_parts(ptr, len) }, m)
    }
    fn rank_head<const N: usize>(self, x: &[f32], scratch: &mut [f32]) -> Option<[Prediction; N]> {
        if !active() || failed() || usb::cancelled() {
            return None;
        }
        let m = self.panel;
        let mut best = match self.reduced::<N>(x, m) {
            Ok(p) => p,
            Err(e) => {
                fail(e);
                return None;
            }
        };
        crate::service();
        if usb::cancelled() {
            return None;
        }
        let rest = VOCAB - m;
        let tail = self.rows(m, rest);
        if let Err(e) = tail.gpu(x, N, scratch, rest, true, || {}) {
            fail(e);
            return None;
        }
        for (p, row) in best.iter_mut().zip(scratch.chunks_exact(rest)) {
            let q = Prediction::ranked(&row[..crate::text::PIECES - m]);
            p.insert(m + q.best, q.score);
            p.insert(m + q.second, q.runner);
        }
        Some(best)
    }
    pub(crate) fn greedy_head(self, x: &[f32], scratch: &mut [f32]) -> Option<Prediction> {
        self.rank_head::<1>(x, scratch).map(|[p]| p)
    }
    pub(crate) fn double_head(self, x: &[f32], scratch: &mut [f32]) -> Option<[Prediction; 2]> {
        self.rank_head::<2>(x, scratch)
    }
    pub(super) fn check_rank<const N: usize>(self, x: &[f32], y: &mut [f32]) -> Result<(), u32> {
        const ROWS: usize = 3840;
        let x = &x[..N * D];
        self.rows(0, ROWS).gpu(x, N, y, ROWS, false, || {})?;
        let actual = self.reduced::<N>(x, ROWS)?;
        for (p, row) in actual.iter().zip(y.chunks_exact(ROWS)) {
            let q = Prediction::ranked(row);
            if p.best != q.best
                || p.second != q.second
                || p.score.to_bits() != q.score.to_bits()
                || p.runner.to_bits() != q.runner.to_bits()
            {
                return Err(15);
            }
        }
        Ok(())
    }
}

#[test]
fn interleaved_ties_and_invalid_dma() {
    let mut data = [0f32; 5 * LANES];
    for i in 0..LANES {
        data[i] = 1.;
        data[LANES + i] = f32::from_bits(if i == 0 { 1 } else { 0 });
        data[2 * LANES + i] = -1.;
        data[3 * LANES + i] = f32::from_bits(2);
    }
    let [p] = merge::<1>(&data, 4 * LANES).unwrap();
    assert_eq!((p.best, p.second), (1, 2));
    for (i, v) in [
        (4 * LANES + 19, f32::from_bits(1)),
        (LANES + 3, f32::from_bits(4)),
        (5, f32::NAN),
        (LANES + 2, f32::from_bits(2)),
    ] {
        let mut bad = data;
        bad[i] = v;
        assert_eq!(merge::<1>(&bad, 4 * LANES).err(), Some(14))
    }
}

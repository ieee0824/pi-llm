//! Several independent Q8 projections of the same vector. No matrix copy,
//! temporary concatenation or cross-processor mutable tensor access.
use super::{Cache, Kind, Matrix, Result, Run, Tensor};
#[cfg(target_arch = "x86_64")]
use crate::qwen4::parallel::{Lane, Q8Kernel};
use crate::qwen4::{parallel::Joint, quant::Input};

#[cfg(target_arch = "x86_64")]
#[inline]
pub(super) unsafe fn tile(kernel: Q8Kernel, input: &Input, data: &[u8], out: &mut [f32]) {
    // SAFETY: the caller supplies complete panels inside a checked
    // AVX-512/VNNI guard. Each implementation checks its slice bounds.
    unsafe {
        match kernel {
            Q8Kernel::Single => input.panels_q8(data, out),
            Q8Kernel::Twin => input.panels_q8_twin(data, out),
            Q8Kernel::Fetch => input.panels_q8_fetch(data, out),
        }
    }
}

impl Cache {
    pub(in crate::qwen4::store) fn projections<const N: usize>(
        &self,
        run: &Run,
        ts: [Tensor; N],
        x: &[f32],
        input: &mut Input,
        outputs: [&mut [f32]; N],
    ) -> Result<()> {
        if !run.supports_prefill()
            || run.seeded()
            || run.joint() == Joint::Separate
            || !matches!(N, 2 | 3)
            || x.len() != 2048
        {
            return Err("Q4 joint shape");
        }
        // Resolve every matrix and every output before preparing the input
        // or dispatching any work. Keep the BSP's RefCell out of the jobs.
        let mut selected = [None; N];
        for (index, t) in ts.iter().enumerate() {
            if t.kind != Kind::Q8
                || t.experts != 1
                || t.cols != x.len()
                || t.rows == 0
                || t.rows % 32 != 0
                || outputs[index].len() != t.rows
            {
                return Err("Q4 joint dimensions");
            }
            let k = self
                .matrices
                .binary_search_by_key(&t.start, |m| m.0.start)
                .map_err(|_| "Q4 joint absent")?;
            let (expected, matrix) = &self.matrices[k];
            if t != expected || matrix.size() != t.rows * t.bytes(t.cols)? {
                return Err("Q4 joint matrix");
            }
            selected[index] = Some(matrix);
        }
        super::super::prepare_q8(Some(run), input, x)?;
        if run.joint() == Joint::ShareInput {
            for (t, out) in ts.into_iter().zip(outputs) {
                self.project(run, t, input, x, out)?;
            }
        } else {
            #[cfg(not(target_arch = "x86_64"))]
            return Err("Q4 joint ISA");
            #[cfg(target_arch = "x86_64")]
            {
                let matrices = selected.map(Option::unwrap);
                let stride = ts[0].bytes(x.len())?;
                let kernel = run.q8_kernel();
                let input: &Input = input;
                // Each job unit is a bundle of one disjoint quarter of
                // each output. All subranges are whole eight-row tiles.
                let mut jobs = quarters(outputs);
                run.split(&mut jobs, 1, |lane, first, work| {
                    let [targets] = work else {
                        return Err("Q4 joint lanes");
                    };
                    for (m, y) in matrices.iter().zip(targets) {
                        project_range(lane, m, first, stride, input, kernel, y)?;
                    }
                    Ok(())
                })?;
            }
        }
        run.record_joint(N);
        Ok(())
    }
}

#[cfg(any(target_arch = "x86_64", test))]
fn quarters<const N: usize>(outputs: [&mut [f32]; N]) -> [[&mut [f32]; N]; 4] {
    let mut pieces = outputs.map(|y| y.chunks_exact_mut(y.len() / 4));
    core::array::from_fn(|_| pieces.each_mut().map(|p| p.next().unwrap()))
}

#[cfg(target_arch = "x86_64")]
fn project_range(
    lane: &Lane,
    m: &Matrix,
    part: usize,
    stride: usize,
    input: &Input,
    kernel: Q8Kernel,
    mut dst: &mut [f32],
) -> Result<()> {
    let limit = super::super::group(stride) / 8 * 8;
    if limit == 0 || part >= 4 || dst.len() % 8 != 0 {
        return Err("Q4 joint guard");
    }
    let mut skip = part * dst.len();
    for slab in m.slabs() {
        if skip >= slab.rows() {
            skip -= slab.rows();
            continue;
        }
        let n = dst.len().min(slab.rows() - skip);
        if n == 0 || n % 8 != 0 || slab.bytes().len() != slab.rows() * stride {
            return Err("Q4 joint slab");
        }
        let bytes = &slab.bytes()[skip * stride..][..n * stride];
        let (here, rest) = dst.split_at_mut(n);
        for (y, b) in here.chunks_mut(limit).zip(bytes.chunks(limit * stride)) {
            // Restore for each bounded chunk, including at matrix boundaries.
            lane.guard(|| {
                // SAFETY: exact guarded row ranges, checked above and before dispatch.
                unsafe { tile(kernel, input, b, y) }
            })?;
        }
        dst = rest;
        if dst.is_empty() {
            return Ok(());
        }
        skip = 0;
    }
    Err("Q4 incomplete joint rows")
}

#[test]
fn unequal_disjoint_output_quarters() {
    use alloc::vec;
    let mut a = vec![0.; 8192];
    let mut b = vec![0.; 512];
    let mut c = vec![0.; 512];
    for (index, rows) in quarters([&mut a, &mut b, &mut c]).into_iter().enumerate() {
        for (i, part) in rows.into_iter().enumerate() {
            part.fill((index + 4 * i) as f32);
        }
    }
    for (i, v) in [a, b, c].into_iter().enumerate() {
        for (index, part) in v.chunks_exact(v.len() / 4).enumerate() {
            assert!(part.iter().all(|&x| x == (index + 4 * i) as f32));
        }
    }
}

mod fixture {
    use super::*;
    use crate::qwen4::store::Source;
    use alloc::{vec, vec::Vec};

    // One synthetic source per tensor. The split crosses a GGUF block.
    struct Raw {
        start: usize,
        data: Vec<u8>,
    }
    impl Source for Raw {
        fn span(&self, at: usize) -> Option<&[u8]> {
            let p = at.checked_sub(self.start)?;
            if p < 119 {
                self.data.get(p..119)
            } else {
                self.data.get(p..)
            }
        }
    }

    fn check<const N: usize>(run: &Run, rows: [usize; N]) -> Result<usize> {
        let cols = 2048;
        let stride = cols / 32 * 34;
        let x: Vec<_> = (0..cols)
            .map(|i| ((i * 11 % 71) as f32 - 31.) / 29.)
            .collect();
        let mut q = Input::new();
        q.prepare(&x, false)?;
        let ts = core::array::from_fn::<_, N, _>(|i| Tensor {
            kind: Kind::Q8,
            start: i << 24,
            rows: rows[i],
            cols,
            experts: 1,
        });
        let mut original = Vec::new();
        let mut matrices = Vec::new();
        let mut state = 0x5c791233u32;
        for t in ts {
            let mut src = Raw {
                start: t.start,
                data: vec![0; stride * t.rows],
            };
            for b in src.data.chunks_exact_mut(34) {
                for w in b.iter_mut() {
                    state = state.wrapping_mul(1664525).wrapping_add(1013904223);
                    *w = (state >> 24) as u8;
                }
                b[1] = (b[1] & 0x87) | 0x28;
            }
            original.extend(src.data.chunks_exact(stride).map(|r| q.dot(r).to_bits()));
            // Deliberately split the largest matrices inside lane ranges.
            let m = Matrix::pack_with_limit(t, &src, 96 * stride)?;
            matrices.push((t, m));
        }
        let cache = Cache::finish(matrices, original.len() * stride)?;
        let mut ys = rows.map(|n| vec![f32::NAN; n + 2]);
        let mut input = Input::new();
        if run.joint() == Joint::Separate {
            for (t, y) in ts.into_iter().zip(&mut ys) {
                super::super::super::prepare_q8(Some(run), &mut input, &x)?;
                cache.project(run, t, &input, &x, &mut y[1..=t.rows])?;
            }
        } else {
            let mut invalid = ts;
            invalid[N - 1].start += 1;
            let targets = ys.each_mut().map(|dst| {
                let end = dst.len() - 1;
                &mut dst[1..end]
            });
            if cache
                .projections(run, invalid, &x, &mut input, targets)
                .is_ok()
                || ys.iter().flatten().any(|v| !v.is_nan())
            {
                return Err("Q4 partial joint output");
            }
            let targets = ys.each_mut().map(|dst| {
                let end = dst.len() - 1;
                &mut dst[1..end]
            });
            cache.projections(run, ts, &x, &mut input, targets)?;
        }
        if ys
            .iter()
            .any(|y| !y[0].is_nan() || !y[y.len() - 1].is_nan())
            || !ys
                .iter()
                .flat_map(|y| &y[1..y.len() - 1])
                .map(|v| v.to_bits())
                .eq(original.iter().copied())
        {
            return Err("Q4 joint values");
        }
        Ok(original.len())
    }

    pub(super) fn run(run: &Run) -> Result<u64> {
        if !run.supports_prefill() || run.seeded() {
            return Err("Q4 joint unavailable");
        }
        let n = check(run, [32, 32])? + check(run, [128, 32])? + check(run, [512, 32, 32])?;
        let expected = if run.joint() == Joint::Separate {
            [7, 0, 0]
        } else {
            [3, 3, 4]
        };
        if run.joint_counts() != expected {
            return Err("Q4 joint input count");
        }
        Ok(n as u64)
    }
}

pub(in crate::qwen4) fn check(run: &Run) -> Result<u64> {
    let n = fixture::run(run)?;
    run.validate()?;
    Ok(n)
}

#[test]
fn joint_plans_only_accept_supported_modes_on_four_lanes() {
    for mode in [
        "j-sfast",
        "j-r-pfast",
        "r-no-kv",
        "j-",
        "r-sfast",
        "r-p8fast",
    ] {
        assert!(!Run::valid(mode, 4));
    }
    for mode in ["r-pfast", "r-vfast", "j-pfast", "j-tvfast", "j-ffast"] {
        assert!(Run::valid(mode, 4) && Run::packed_name(mode) && Run::q8_name(mode));
        assert!(!Run::valid(mode, 2) && !Run::valid(mode, 1));
        assert!(Run::new(mode, 4, false).is_err());
        if crate::qwen4::wide_available() {
            let r = Run::new(mode, 4, true).unwrap();
            assert_eq!(check(&r), Ok(800));
        }
    }
}

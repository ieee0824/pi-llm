//! Optional, request-independent views of the matrix-vector tensors.
//! All allocation and conversion happen on the BSP before any AP runs.
pub(super) mod exact;
pub(in crate::qwen4) mod joint;
mod line;
mod many;
mod mixer;
#[cfg(any(target_arch = "x86_64", test))]
mod span;
use super::{lookup, quant, tiles::Matrix, Kind, Result, Run, Scratch, Source, Tensor};
use alloc::vec::Vec;
#[cfg(target_arch = "x86_64")]
use core::cell::RefCell;

const NAMES: [&str; 19] = [
    "attn_k.weight",
    "attn_output.weight",
    "attn_q.weight",
    "attn_qkv_gate.weight",
    "attn_v.weight",
    "ffn_down_shexp.weight",
    "ffn_gate_shexp.weight",
    "ffn_up_shexp.weight",
    "hc_attn_down_inject.weight",
    "hc_attn_up.weight",
    "output.weight",
    "ple_key.weight",
    "ple_value.weight",
    "ssm_out.weight",
    "hc_ffn_down_inject.weight",
    "hc_ffn_up.weight",
    "output_hc_down.weight",
    "output_hc_up.weight",
    "ssm_beta_alpha.weight",
];
const N: usize = 415;
// Whole 8-row tiles, excluding the four trailing injection rows.
const BYTES: usize = 2_233_794_560 + 351_797_248;

fn catalogue() -> impl Iterator<Item = Tensor> {
    (0..=super::super::LAYERS)
        .flat_map(|layer| NAMES.iter().filter_map(move |name| lookup(layer, name)))
}

pub(super) fn enabled(run: &Run, kind: Kind) -> bool {
    (kind == Kind::Q8 && run.panel8()) || (kind == Kind::Bf16 && run.panel16())
}

pub(super) struct Cache {
    matrices: Vec<(Tensor, Matrix)>,
    exact: Option<exact::Exact>,
    line: Option<Vec<Option<Matrix>>>,
    bytes: usize,
    // The BSP alone owns the scratch borrow. Workers get only the
    // initialized, immutable prefix for the current matrix.
    #[cfg(target_arch = "x86_64")]
    seeds: RefCell<Vec<[i32; 4]>>,
}

impl Scratch {
    pub(in crate::qwen4) fn prepare_panels(&mut self, src: &impl Source) -> Result<(usize, usize)> {
        if let Some(s) = self.panel_info() {
            return Ok(s);
        }
        if !self.wide {
            return Err("Q4 panels need VNNI");
        }
        // Publish only the complete cache. Failure frees all temporary slabs.
        self.panels = Some(Cache::build(src)?);
        Ok((BYTES, N))
    }

    pub(in crate::qwen4) fn panel_info(&self) -> Option<(usize, usize)> {
        self.panels.as_ref().map(|p| (p.bytes, p.matrices.len()))
    }
}

impl Cache {
    fn build(src: &impl Source) -> Result<Self> {
        let mut matrices = Vec::new();
        matrices
            .try_reserve_exact(N)
            .map_err(|_| "Q4 matrix table")?;
        let mut bytes = 0;
        for t in catalogue() {
            let m = Matrix::pack(t, src)?;
            if m.size() != t.bytes(t.rows / 8 * 8 * t.cols)? {
                return Err("Q4 panel extent");
            }
            bytes += m.size();
            matrices.push((t, m));
        }
        matrices.sort_unstable_by_key(|v| v.0.start);
        if matrices.len() != N
            || bytes != BYTES
            || matrices.windows(2).any(|w| w[0].0.start == w[1].0.start)
        {
            return Err("Q4 panel dimensions");
        }
        Self::finish(matrices, bytes)
    }

    pub(super) fn one(t: Tensor, src: &impl Source) -> Result<Self> {
        let m = Matrix::pack(t, src)?;
        let bytes = m.size();
        Self::finish(alloc::vec![(t, m)], bytes)
    }

    pub(super) fn finish(matrices: Vec<(Tensor, Matrix)>, bytes: usize) -> Result<Self> {
        #[cfg(target_arch = "x86_64")]
        let seeds = {
            // 16 KiB once per cache, never per lane, slab, or request.
            let mut v = Vec::new();
            v.try_reserve_exact(16 * 2048 / 32)
                .map_err(|_| "Q4 seed memory")?;
            v.resize(16 * 2048 / 32, [0; 4]);
            RefCell::new(v)
        };
        Ok(Self {
            matrices,
            exact: None,
            line: None,
            bytes,
            #[cfg(target_arch = "x86_64")]
            seeds,
        })
    }

    pub(super) fn project(
        &self,
        run: &Run,
        t: Tensor,
        input: &quant::Input,
        x: &[f32],
        output: &mut [f32],
    ) -> Result<()> {
        let i = self
            .matrices
            .binary_search_by_key(&t.start, |v| v.0.start)
            .map_err(|_| "Q4 panel absent")?;
        let (expected, matrix) = &self.matrices[i];
        if t != *expected || x.len() != t.cols || output.len() != t.rows / 8 * 8 {
            return Err("Q4 panel shape");
        }
        let stride = t.bytes(t.cols)?;
        let limit = run.local().single_rows(stride) / 8 * 8;
        if limit == 0 || !run.fast_dense() {
            return Err("Q4 panel CPU");
        }
        #[cfg(not(target_arch = "x86_64"))]
        {
            let _ = (matrix, input);
            Err("Q4 panel ISA")
        }
        #[cfg(target_arch = "x86_64")]
        {
            if t.kind == Kind::Bf16 {
                if let Some(bits) = run.exact_dense() {
                    let exact = self.exact.as_ref().ok_or("Q4 exact BF16 unavailable")?;
                    if exact.project(i, run, x, stride, limit, output, bits)? {
                        run.record_stream(2, 1);
                        return Ok(());
                    }
                    // Input outside the proven interval. Keep the original
                    // BF16 product rounding, even on a single tiny value.
                    run.record_stream(3, 1);
                }
            }
            // Select the kernel before dispatch. No worker captures the
            // BSP's Run, RefCell or mutable borrow guard. Each invocation
            // below runs inside project_tiles' per-lane SIMD guard.
            use crate::qwen4::parallel::Stride;
            let choice = run.q8_choice(t.family());
            if t.kind == Kind::Q8 && t.cols == 2048 && choice == 7 && run.dot() != 0 {
                return self.project_dots(matrix, run, input, stride, limit, output);
            }
            let stride_plan = match choice {
                1 => Some(Stride::Three),
                2 => Some(Stride::Four),
                3 => Some(Stride::Seed),
                4 => Some(Stride::Page),
                _ => run.stride(),
            };
            if t.kind == Kind::Q8 && run.line_q8() {
                let view = self.line_matrix(i)?;
                line::validate(t, view)?;
                let limit = limit / 16 * 16;
                if limit == 0 {
                    return Err("Q4 line limit");
                }
                Self::project_tiles(view, run, stride, limit, output, |b, y| {
                    // SAFETY: each slab holds a multiple of 64 rows, split
                    // over four CPUs in 8-row units and limited in 16s.
                    unsafe { input.panels_q8_line(b, y) }
                })
            } else if t.kind == Kind::Q8 && (run.seeded() || stride_plan == Some(Stride::Seed)) {
                let mut slot = self.seeds.try_borrow_mut().map_err(|_| "Q4 seed busy")?;
                let seeds = slot.get_mut(..t.cols / 32).ok_or("Q4 seed width")?;
                let mut ready = false;
                run.local().guard(|| {
                    // SAFETY: the BSP has the checked wide features. No
                    // nested worker job or guard is active during setup.
                    ready = unsafe { input.prepare_q8_seeds(seeds) };
                })?;
                if !ready {
                    return Err("Q4 seed input");
                }
                let seeds: &[[i32; 4]] = seeds;
                Self::project_tiles(matrix, run, stride, limit, output, |block, dst| {
                    // SAFETY: complete guarded tiles, seeds for this input.
                    unsafe {
                        if let Some(s) = stride_plan {
                            input.panels_q8_stride(s, block, dst, seeds);
                        } else {
                            input.panels_q8_seeded(block, dst, seeds);
                        }
                    }
                })
            } else if t.kind == Kind::Q8 {
                if let Some(plan) = stride_plan {
                    return Self::project_tiles(
                        matrix,
                        run,
                        stride,
                        limit,
                        output,
                        |block, dst| {
                            // SAFETY: complete tiles from this slab. Seed is
                            // handled above, within the same protection limits.
                            unsafe { input.panels_q8_stride(plan, block, dst, &[]) }
                        },
                    );
                }
                let kernel = run.q8_kernel();
                if choice == 7 && matrix.slabs().len() > 1 {
                    return span::project(matrix, run, stride, limit, output, |block, dst| {
                        // SAFETY: disjoint whole 8-row tiles inside each lane guard.
                        unsafe { joint::tile(kernel, input, block, dst) }
                    });
                }
                if matches!(choice, 5 | 6) && t.cols == 2048 {
                    return Self::project_tiles(
                        matrix,
                        run,
                        stride,
                        limit,
                        output,
                        |block, dst| {
                            // SAFETY: guarded Twin CPU, exact width and complete tiles.
                            unsafe { input.panels_q8_lead(block, dst, choice) }
                        },
                    );
                }
                Self::project_tiles(matrix, run, stride, limit, output, |block, dst| {
                    // SAFETY: complete guarded tiles, within the original
                    // row and byte bounds of this lane.
                    unsafe { joint::tile(kernel, input, block, dst) }
                })
            } else {
                Self::project_tiles(matrix, run, stride, limit, output, |block, dst| {
                    // SAFETY: complete guarded tiles, checked BF16 width.
                    unsafe { super::super::dense::panels_bf16(x, block, dst) }
                })
            }
        }
    }

    // Use the same dispatch and guard bounds for every arithmetic variant.
    // The existing 16-position scratch can hold 64 seeds and nine words per
    // block. No worker sees the RefCell or a mutable table.
    #[cfg(target_arch = "x86_64")]
    fn project_dots(
        &self,
        matrix: &Matrix,
        run: &Run,
        input: &quant::Input,
        stride: usize,
        limit: usize,
        output: &mut [f32],
    ) -> Result<()> {
        use crate::qwen4::parallel::Stride;
        use quant::dot::{Masks, BLOCKS};
        let variant = run.dot();
        let mut slot = self.seeds.try_borrow_mut().map_err(|_| "Q4 seed busy")?;
        let (seeds, scratch) = slot.split_at_mut_checked(BLOCKS).ok_or("Q4 seed width")?;
        let (words, _) = scratch.as_chunks_mut::<9>();
        let words = words.get_mut(..BLOCKS).ok_or("Q4 pair width")?;
        let mut masks = Some(Masks::default());
        if variant != 4 {
            run.local().guard(|| {
                // SAFETY: the same guarded BSP features as the original seed plan.
                if !unsafe { input.prepare_q8_seeds(seeds) } {
                    masks = None;
                } else if variant == 1 {
                    masks = input.prepare_pairs(words);
                }
            })?;
        }
        let masks = masks.ok_or("Q4 pair input")?;
        run.record_dot(output.len(), masks.counts());
        let (seeds, words) = (&*seeds, &*words);
        span::project(matrix, run, stride, limit, output, |block, dst| {
            // SAFETY: all tiles are complete, inside a lane guard, and the
            // preparation above produced exactly this input's immutable tables.
            unsafe {
                match variant {
                    1 => input.panels_q8_digits(block, dst, seeds, words, masks),
                    2 => input.panels_q8_stride(Stride::Seed, block, dst, seeds),
                    3 => input.panels_q8_sixteen::<true>(block, dst, seeds),
                    4 => input.panels_q8_sixteen::<false>(block, dst, &[]),
                    _ => unreachable!(),
                }
            }
        })
    }

    #[cfg(target_arch = "x86_64")]
    fn project_tiles(
        matrix: &Matrix,
        run: &Run,
        stride: usize,
        limit: usize,
        mut output: &mut [f32],
        kernel: impl Fn(&[u8], &mut [f32]) + Sync,
    ) -> Result<()> {
        for slab in matrix.slabs() {
            let count = slab.rows();
            let data = slab.bytes();
            if count == 0 || count % 8 != 0 || count > output.len() || data.len() != count * stride
            {
                return Err("Q4 slab length");
            }
            let (out, rest) = output.split_at_mut(count);
            output = rest;
            run.split(out, 8, |lane, first, y| {
                let data = &data[first * 8 * stride..][..y.len() * stride];
                for (dst, block) in y.chunks_mut(limit).zip(data.chunks(limit * stride)) {
                    lane.guard(|| kernel(block, dst))?;
                }
                Ok(())
            })?;
        }
        if !output.is_empty() {
            return Err("Q4 uncovered rows");
        }
        Ok(())
    }
}

#[test]
fn all_packed_tensors_have_known_shapes_and_extents() {
    let mut previous = 0;
    let mut list: Vec<_> = catalogue().collect();
    list.sort_unstable_by_key(|t| t.start);
    let mut q = (0, 0);
    let mut b = (0, 0);
    for t in list {
        assert!(t.start >= previous && t.experts == 1);
        previous = t.start + t.bytes(t.rows * t.cols).unwrap();
        assert!(t.cols % 256 == 0 && t.rows % 8 == if t.rows == 260 { 4 } else { 0 });
        let total = match t.kind {
            Kind::Q8 => &mut q,
            Kind::Bf16 => &mut b,
            _ => unreachable!(),
        };
        total.0 += 1;
        total.1 += t.bytes(t.rows / 8 * 8 * t.cols).unwrap();
    }
    assert_eq!(q, (303, 2_233_794_560));
    assert_eq!(b, (112, 351_797_248));
    assert_eq!((q.0 + b.0, q.1 + b.1), (N, BYTES));
}

#[test]
fn partial_packing_never_becomes_visible() {
    struct Empty;
    impl Source for Empty {
        fn span(&self, _: usize) -> Option<&[u8]> {
            None
        }
    }
    let mut scratch = Scratch::new(false).unwrap();
    scratch.wide = true;
    assert!(scratch.prepare_panels(&Empty).is_err());
    assert_eq!(scratch.panel_info(), None);
}

#[cfg(not(target_os = "uefi"))]
#[test]
fn seed_setup_precedes_dispatch_and_failure_never_publishes_a_table() {
    struct Bytes(Vec<u8>);
    impl Source for Bytes {
        fn span(&self, at: usize) -> Option<&[u8]> {
            self.0.get(at..)
        }
    }
    let t = Tensor {
        kind: Kind::Q8,
        start: 0,
        cols: 256,
        rows: 32,
        experts: 1,
    };
    let mut data = alloc::vec![0u8; t.bytes(t.rows * t.cols).unwrap()];
    for (i, block) in data.chunks_exact_mut(34).enumerate() {
        block[..2].copy_from_slice(&0x3c00u16.to_le_bytes());
        block[2..].fill(i as u8);
    }
    let cache = Cache::one(t, &Bytes(data)).unwrap();
    let wide = super::supported();
    let run = Run::new("sfast", 4, wide).unwrap();
    let mut q = quant::Input::new();
    let x = [1.; 256];
    let mut y = [f32::NAN; 32];
    if !wide {
        assert_eq!(cache.project(&run, t, &q, &x, &mut y), Err("Q4 panel CPU"));
        assert!(y.iter().all(|v| v.is_nan()));
        return;
    }
    assert_eq!(cache.project(&run, t, &q, &x, &mut y), Err("Q4 seed input"));
    assert_eq!(run.stats().jobs, 0);
    assert!(y.iter().all(|v| v.is_nan()));
    q.prepare(&x, false).unwrap();
    let baseline = Run::new("pfast", 4, wide).unwrap();
    let mut expected = [f32::NAN; 32];
    #[cfg(target_arch = "x86_64")]
    let busy = cache.seeds.borrow_mut();
    cache.project(&baseline, t, &q, &x, &mut expected).unwrap();
    #[cfg(target_arch = "x86_64")]
    {
        assert_eq!(cache.project(&run, t, &q, &x, &mut y), Err("Q4 seed busy"));
        assert_eq!(run.stats().jobs, 0);
        assert!(y.iter().all(|v| v.is_nan()));
        drop(busy);
    }
    let before = run.stats().entered;
    cache.project(&run, t, &q, &x, &mut y).unwrap();
    assert!(expected.iter().all(|v| v.is_finite()));
    assert_eq!(expected.map(f32::to_bits), y.map(f32::to_bits));
    let after = run.stats().entered;
    // Exactly one setup on the BSP plus one complete tile per lane.
    assert_eq!(after[0] - before[0], 2);
    for lane in 1..4 {
        assert_eq!(after[lane] - before[lane], 1);
    }
    run.validate().unwrap();
    baseline.validate().unwrap();
}

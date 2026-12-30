//! Optional, request-independent views of the matrix-vector tensors.
//! All allocation and conversion happen on the BSP before any AP runs.
pub(in crate::qwen4) mod joint;
mod many;
mod mixer;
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

    fn finish(matrices: Vec<(Tensor, Matrix)>, bytes: usize) -> Result<Self> {
        #[cfg(target_arch = "x86_64")]
        let seeds = {
            // 4 KiB once per cache, never per lane, slab, or request.
            let mut v = Vec::new();
            v.try_reserve_exact(8192 / 32)
                .map_err(|_| "Q4 seed memory")?;
            v.resize(8192 / 32, [0; 4]);
            RefCell::new(v)
        };
        Ok(Self {
            matrices,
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
        let limit = super::group(stride) / 8 * 8;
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
            // Select the kernel before dispatch. No worker captures the
            // BSP's Run, RefCell or mutable borrow guard. Each invocation
            // below runs inside project_tiles' per-lane SIMD guard.
            if t.kind == Kind::Q8 && run.seeded() {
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
                    unsafe { input.panels_q8_seeded(block, dst, seeds) }
                })
            } else if t.kind == Kind::Q8 {
                let kernel = run.q8_kernel();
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

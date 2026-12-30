//! Dispatch the eight routed experts as a single job. A worker owns every
//! intermediate for its selection slots, including the down-projection input.
use super::{lookup, quant, quant_rows, Kind, Source, Tensor};
use crate::qwen4::{
    moe::{silu_up, INNER, USED},
    parallel::{Lane, Run},
    Result, D,
};
use alloc::{vec, vec::Vec};

mod group;
pub(in crate::qwen4) mod probe;
pub(super) use group::grouped;

const MAX_ROW: usize = D / 256 * 144; // 2048 Q4_K coefficients

struct Expert {
    gate: Vec<f32>,
    up: Vec<f32>,
    down: Vec<f32>,
    hidden: quant::Input,
    crossing: Vec<u8>,
}

impl Expert {
    fn new() -> Self {
        Self {
            gate: vec![0.0; INNER],
            up: vec![0.0; INNER],
            down: vec![0.0; D],
            hidden: quant::Input::new(),
            crossing: vec![0; 3 * MAX_ROW],
        }
    }
}

pub(super) struct Scratch {
    input: quant::Input,
    grouped_inputs: Vec<quant::Input>,
    slots: Vec<Expert>,
    pub(super) packed: Option<super::stream::Experts>,
}

impl Scratch {
    pub(super) fn new() -> Self {
        Self {
            input: quant::Input::new(),
            grouped_inputs: Vec::new(),
            slots: (0..USED).map(|_| Expert::new()).collect(),
            packed: None,
        }
    }
}

// Each pinned expert matrix is 576 KiB, contained in one GGUF shard and
// spanning at most two 64 MiB pages. Keep only whole rows in the two views.
// The BSP copies the one possible split row into that matrix's private slot.
#[derive(Clone, Copy, Default)]
struct View<'a> {
    first: &'a [u8],
    last: &'a [u8],
    stride: usize,
    crossed: bool,
    packed: Option<bool>,
}

impl<'a> View<'a> {
    fn bind(src: &'a impl Source, t: Tensor, id: usize, crossing: &mut [u8]) -> Result<Self> {
        if id >= t.experts {
            return Err("invalid expert index");
        }
        let stride = t.bytes(t.cols)?;
        let elems = t.rows * t.cols;
        let (start, len) = t.range(id * elems, elems)?;
        let head = src
            .span(start)
            .filter(|b| !b.is_empty())
            .ok_or("missing expert")?;
        if head.len() >= len {
            return Ok(Self {
                first: &head[..len],
                last: &[],
                stride,
                crossed: false,
                packed: None,
            });
        }
        let tail = src
            .span(start + head.len())
            .and_then(|b| b.get(..len - head.len()))
            .ok_or("short expert matrix")?;
        let left = head.len() % stride;
        let right = if left == 0 { 0 } else { stride - left };
        let (first, partial) = head.split_at(head.len() - left);
        let (rest, last) = tail.split_at(right);
        if left != 0 {
            let row = crossing.get_mut(..stride).ok_or("expert row size")?;
            row[..left].copy_from_slice(partial);
            row[left..].copy_from_slice(rest);
        }
        Ok(Self {
            first,
            last,
            stride,
            crossed: left != 0,
            packed: None,
        })
    }

    fn project(
        self,
        lane: &Lane,
        fast: bool,
        q: &quant::Input,
        crossing: &[u8],
        mut dst: &mut [f32],
    ) -> Result<()> {
        if let Some(word) = self.packed {
            return super::stream::expert_rows(lane, q, self.first, self.stride, dst, word);
        }
        let mid = if self.crossed {
            &crossing[..self.stride]
        } else {
            &[]
        };
        for data in [self.first, mid, self.last] {
            if !data.is_empty() {
                let (rows, rest) = dst.split_at_mut(data.len() / self.stride);
                quant_rows(lane, fast, q, data, self.stride, rows)?;
                dst = rest;
            }
        }
        debug_assert!(dst.is_empty());
        Ok(())
    }
}

pub(super) fn matrices(layer: usize) -> Result<[Tensor; 3]> {
    let get = |name: &str, cols, rows| {
        lookup(layer, name)
            .filter(|t| t.kind == Kind::Q4 && t.cols == cols && t.rows == rows)
            .ok_or("expert matrix shape")
    };
    Ok([
        get("ffn_gate_exps.weight", D, INNER)?,
        get("ffn_up_exps.weight", D, INNER)?,
        get("ffn_down_exps.weight", INNER, D)?,
    ])
}

fn prepare(lane: &Lane, vector: bool, q: &mut quant::Input, x: &[f32]) -> Result<()> {
    if !vector {
        return q.prepare(x, true);
    }
    #[cfg(target_arch = "x86_64")]
    if lane.wide() && matches!(x.len(), D | INNER) {
        let mut result = Err("Q4 expert conversion");
        lane.guard(|| {
            // SAFETY: this worker passed the wide checks. One activation
            // contains at most 2048 float values.
            result = unsafe { q.prepare_k_vector(x) };
        })?;
        return result;
    }
    #[cfg(not(target_arch = "x86_64"))]
    let _ = lane;
    Err("Q4 expert SIMD")
}

impl Expert {
    fn single(
        &mut self,
        lane: &Lane,
        input: &quant::Input,
        views: [View<'_>; 3],
        fast: bool,
        silu: bool,
        vector: bool,
    ) -> Result<()> {
        let [gate, up, down] = views;
        let (g, rest) = self.crossing.split_at(MAX_ROW);
        let (u, d) = rest.split_at(MAX_ROW);
        gate.project(lane, fast, input, g, &mut self.gate)?;
        up.project(lane, fast, input, u, &mut self.up)?;
        silu_up(silu.then_some(lane), &mut self.gate, &self.up)?;
        prepare(lane, vector, &mut self.hidden, &self.gate)?;
        down.project(lane, fast, &self.hidden, d, &mut self.down)
    }
}

pub(super) fn compute(
    s: &mut Scratch,
    src: &impl Source,
    run: &Run,
    layer: usize,
    ids: &[(usize, f32); USED],
    x: &[f32],
    out: &mut [f32],
) -> Result<()> {
    if x.len() != D || out.len() != D {
        return Err("expert dimensions");
    }
    let weights = matrices(layer)?;
    let vector = run.expert_plan.vector;
    prepare(run.local(), vector, &mut s.input, x)?;
    let input = &s.input;
    // Source itself may not be Sync. Resolve every read on the BSP before
    // publishing the job, including any split block and the final matrix.
    let mut views = [[View::default(); 3]; USED];
    for ((slot, view), &(id, _)) in s.slots.iter_mut().zip(&mut views).zip(ids) {
        if let Some(word) = run.stream_q4() {
            let packed = s.packed.as_ref().ok_or("Q4 packed experts missing")?;
            for (which, (v, t)) in view.iter_mut().zip(weights).enumerate() {
                *v = View {
                    first: packed.matrix(layer, which, id)?,
                    stride: quant::stream::stride(t.cols)?,
                    packed: Some(word),
                    ..View::default()
                };
            }
        } else {
            for ((v, t), row) in view
                .iter_mut()
                .zip(weights)
                .zip(slot.crossing.chunks_exact_mut(MAX_ROW))
            {
                *v = View::bind(src, t, id, row)?;
            }
        }
    }
    let fast = run.fast_quant();
    let silu = run.silu();
    run.split(&mut s.slots[..USED], 1, |lane, start, slots| {
        for (i, slot) in slots.iter_mut().enumerate() {
            slot.single(lane, input, views[start + i], fast, silu, vector)?;
        }
        Ok(())
    })?;
    // Preserve the scalar path's individual product rounding and selection
    // order, independent of expert ID, worker count or completion order.
    out.fill(0.0);
    for (slot, &(_, p)) in s.slots.iter().zip(ids) {
        for (v, &a) in out.iter_mut().zip(&slot.down) {
            *v += p * a;
        }
    }
    Ok(())
}

pub(super) mod fixture {
    use super::*;
    use crate::qwen4::math;
    use core::cell::Cell;

    const LAYER: usize = 39;
    const BYTES: usize = 576 * 1024;
    const IDS: [(usize, f32); USED] = [
        (255, 0.25),
        (0, 0.2),
        (91, 0.15),
        (17, 0.125),
        (32, 0.1),
        (2, 0.075),
        (1, 0.0625),
        (188, 0.0375),
    ];

    // Give every projection a distinct 576 KiB window into a small synthetic
    // Q4_K fixture. The Cell keeps Source non-Sync, as on the reference host.
    struct Data {
        tensors: [Tensor; 3],
        data: Vec<u8>,
        reads: Cell<usize>,
        missing: Option<(usize, usize)>,
    }

    impl Data {
        fn new() -> Self {
            let mut data = vec![0; BYTES + 256 * 3 * 144];
            let mut seed = 991u32;
            for block in data.chunks_exact_mut(144) {
                for b in block.iter_mut() {
                    seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
                    *b = (seed >> 24) as u8;
                }
                block[1] = 0x08;
                block[3] = 0x0c;
            }
            Self {
                tensors: matrices(LAYER).unwrap(),
                data,
                reads: Cell::new(0),
                missing: None,
            }
        }

        fn window(&self, matrix: usize, id: usize) -> &[u8] {
            let start = (3 * id + matrix) * 144;
            &self.data[start..start + BYTES]
        }
    }

    impl Source for Data {
        fn span(&self, offset: usize) -> Option<&[u8]> {
            self.reads.set(self.reads.get() + 1);
            for (m, t) in self.tensors.iter().enumerate() {
                if !(t.start..t.start + t.experts * BYTES).contains(&offset) {
                    continue;
                }
                let relative = offset - t.start;
                let (id, at) = (relative / BYTES, relative % BYTES);
                if self.missing == Some((m, id)) && at != 0 {
                    return None;
                }
                let stride = BYTES / t.rows;
                let cut = [1, stride - 1, stride, 3 * stride + 17, BYTES - 1, BYTES][(id + m) % 6];
                let end = if at < cut { cut } else { BYTES };
                return Some(&self.window(m, id)[at..end]);
            }
            None
        }
    }

    // Whole contiguous matrices, independent input preparation for each
    // projection, and the scalar row oracle. No view or parallelism involved.
    fn reference(data: &Data, x: &[f32], ids: [(usize, f32); USED]) -> (Vec<f32>, Vec<f32>) {
        let mut q = quant::Input::new();
        let mut mv = |m, id, src: &[f32], dst: &mut [f32]| {
            q.prepare(src, true).unwrap();
            let stride = src.len() / 256 * 144;
            for (v, row) in dst.iter_mut().zip(data.window(m, id).chunks_exact(stride)) {
                *v = q.dot(row);
            }
        };
        let mut products = vec![0.0; INNER * USED];
        let mut up = vec![0.0; INNER];
        let mut down = vec![0.0; D];
        let mut out = vec![0.0; D];
        for ((id, p), gate) in ids.into_iter().zip(products.chunks_exact_mut(INNER)) {
            mv(0, id, x, gate);
            mv(1, id, x, &mut up);
            for i in 0..INNER {
                gate[i] = math::silu(gate[i]) * up[i];
            }
            mv(2, id, gate, &mut down);
            for i in 0..D {
                out[i] += p * down[i];
            }
        }
        (out, products)
    }

    // A one-bit change in SiLU can disappear in Q8_K. Compare all
    // products before quantization, including in the UEFI probe.
    fn products_match(s: &Scratch, products: &[f32]) -> bool {
        s.slots
            .iter()
            .flat_map(|s| &s.gate)
            .map(|v| v.to_bits())
            .eq(products.iter().map(|v| v.to_bits()))
    }

    pub(in crate::qwen4::store) fn check(run: &Run) -> Result<usize> {
        let data = Data::new();
        let x: Vec<f32> = (0..D)
            .map(|i| ((i * 43 % 127) as f32 - 63.0) / 37.0)
            .collect();
        let (expected, products) = reference(&data, &x, IDS);
        let mut out = vec![f32::NAN; D];
        let mut scratch = Scratch::new();
        compute(&mut scratch, &data, run, LAYER, &IDS, &x, &mut out)?;
        if !products_match(&scratch, &products) {
            return Err("Q4 routed gate mismatch");
        }
        if data.reads.get() != 46
            || !expected.iter().any(|&v| v != 0.0)
            || expected
                .iter()
                .zip(out)
                .any(|(&a, b)| !a.is_finite() || a.to_bits() != b.to_bits())
        {
            return Err("Q4 routed probe");
        }
        Ok(D)
    }

    #[path = "pair.rs"]
    mod pair;
    pub(in crate::qwen4) use pair::check_group;

    #[test]
    fn grouped_projections_match_serial_bits_across_split_rows_and_retry() {
        let mut s = Scratch::new();
        let mut data = Data::new();
        let x: Vec<f32> = (0..D)
            .map(|i| ((i * 43 % 127) as f32 - 63.0) / 37.0)
            .collect();
        let mut out = vec![77.0; D];
        let run = Run::new("experts", 4, false).unwrap();
        let mut invalid = IDS;
        invalid[0].0 = 256;
        assert!(compute(&mut s, &data, &run, LAYER, &invalid, &x, &mut out).is_err());
        assert!(compute(&mut s, &data, &run, LAYER, &IDS, &x[1..], &mut out).is_err());
        // Fail the second fragment of the final down projection.
        data.missing = Some((2, IDS[7].0));
        assert!(compute(&mut s, &data, &run, LAYER, &IDS, &x, &mut out).is_err());
        assert_eq!(run.stats().jobs, 0);
        assert!(out.iter().all(|&v| v == 77.0));
        data.missing = None;
        let (expected, products) = reference(&data, &x, IDS);
        assert!(expected.iter().all(|v| v.is_finite()));
        assert!(expected.iter().any(|&v| v != 0.0));
        data.reads.set(0);
        compute(&mut s, &data, &run, LAYER, &IDS, &x, &mut out).unwrap();
        assert_eq!(data.reads.get(), 46); // 22 fragmented and 2 contiguous matrices
        assert_eq!(run.stats().jobs, 1);
        assert_eq!(run.stats().work, [2; 4]);
        run.validate().unwrap();
        for (v, a) in out.iter().zip(&expected) {
            assert_eq!(v.to_bits(), a.to_bits());
        }
        assert!(products_match(&s, &products));
        let silu = Run::new("silu", 4, crate::qwen4::wide_available()).unwrap();
        out.fill(f32::NAN);
        compute(&mut s, &data, &silu, LAYER, &IDS, &x, &mut out).unwrap();
        assert_eq!(silu.stats().jobs, 1);
        assert_eq!(silu.stats().work, [2; 4]);
        assert!(products_match(&s, &products));
        for (v, a) in out.iter().zip(&expected) {
            assert_eq!(v.to_bits(), a.to_bits());
        }
        silu.validate().unwrap();
        if crate::qwen4::wide_available() {
            let wide = Run::new("experts", 4, true).unwrap();
            out.fill(f32::NAN);
            compute(&mut s, &data, &wide, LAYER, &IDS, &x, &mut out).unwrap();
            assert_eq!(wide.stats().jobs, 1);
            assert_eq!(wide.stats().work, [2; 4]);
            // Each worker adds a local activation guard for each of its two experts.
            assert_eq!(silu.stats().entered, wide.stats().entered.map(|n| n + 2));
            wide.validate().unwrap();
            for (v, a) in out.iter().zip(&expected) {
                assert_eq!(v.to_bits(), a.to_bits());
            }
        }
    }
}

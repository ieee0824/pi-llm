//! Offsets are fixed by the three authenticated Q4_K_M shards. The two
//! backing stores are a set of read-only host maps and disjoint EFI pages.
//! They expose only initialized prefixes, never a guessed physical address.
use super::{
    parallel::{self, Lane, Run},
    quant, Result, Weights,
};
pub(super) mod decode_probe;
pub(super) mod pages;
mod panels;
pub(super) use panels::exact::probe as exact_probe;
pub(super) use panels::joint::check as joint_probe;
pub(super) mod q8_probe;
mod routed;
pub(super) use routed::{
    fixture::check_group,
    probe::{check_k, check_stream_pair},
};
mod stream;
mod tiles;
use alloc::{vec, vec::Vec};

pub trait Source {
    /// Longest accessible prefix starting at this logical file offset.
    fn span(&self, offset: usize) -> Option<&[u8]>;
    fn trace(&self, _layer: usize, _name: &str, _values: &[f32]) {}
}

#[derive(Debug, Clone, Copy, PartialEq)]
enum Kind {
    Q4,
    Q8,
    Iq4,
    F32,
    Bf16,
}
#[derive(Debug, Clone, Copy, PartialEq)]
struct Tensor {
    kind: Kind,
    start: usize,
    cols: usize,
    rows: usize,
    experts: usize,
}
include!("catalogue.rs");

impl Tensor {
    // Disjoint single-position families. The large 2048-wide matrices
    // account for most bytes, but have very different job boundaries.
    fn family(self) -> usize {
        match (self.cols, self.rows) {
            (2048, 248320) => 0, // vocabulary
            (2048, 12288) => 1,  // recurrent QKV and gate
            (2048, _) => 2,
            (4096, _) => 3,
            (256 | 512, _) => 4,
            _ => 5, // 8192-column HC down projections
        }
    }

    fn bytes(self, count: usize) -> Result<usize> {
        let (block, size) = match self.kind {
            Kind::Q4 => (256, 144),
            Kind::Q8 => (32, 34),
            Kind::Iq4 => (32, 18),
            Kind::F32 => (1, 4),
            Kind::Bf16 => (1, 2),
        };
        if count % block != 0 {
            return Err("partial weight block");
        }
        (count / block).checked_mul(size).ok_or("weight length")
    }

    fn range(self, offset: usize, n: usize) -> Result<(usize, usize)> {
        let limit = self.cols * self.rows * self.experts;
        if offset > limit || n > limit - offset {
            return Err("weight offset");
        }
        Ok((self.start + self.bytes(offset)?, self.bytes(n)?))
    }
}

fn copy_bytes(src: &impl Source, mut offset: usize, mut target: &mut [u8]) -> Result<()> {
    while !target.is_empty() {
        let b = src
            .span(offset)
            .filter(|b| !b.is_empty())
            .ok_or("missing bytes")?;
        let n = target.len().min(b.len());
        target[..n].copy_from_slice(&b[..n]);
        offset += n;
        target = &mut target[n..];
    }
    Ok(())
}

fn decode(kind: Kind, b: &[u8], out: &mut [f32]) -> Result<()> {
    match kind {
        Kind::Q8 => quant::decode_q8(b, out),
        Kind::Iq4 => quant::decode_iq4(b, out),
        Kind::Bf16 => {
            for (v, w) in out.iter_mut().zip(b.chunks_exact(2)) {
                *v = f32::from_le_bytes([0, 0, w[0], w[1]]);
            }
        }
        Kind::F32 => {
            for (v, w) in out.iter_mut().zip(b.chunks_exact(4)) {
                *v = f32::from_le_bytes([w[0], w[1], w[2], w[3]]);
            }
        }
        Kind::Q4 => return Err("expert row requires dot"),
    }
    Ok(())
}

fn read(src: &impl Source, t: Tensor, offset: usize, out: &mut [f32]) -> Result<()> {
    let (start, len) = t.range(offset, out.len())?;
    if let Some(b) = src.span(start).and_then(|b| b.get(..len)) {
        return decode(t.kind, b, out);
    }
    // Rare block crossing a page boundary. Never inside the SIMD guard.
    let mut data = vec![0; len];
    copy_bytes(src, start, &mut data)?;
    decode(t.kind, &data, out)
}

#[inline]
fn bf16(v: f32) -> f32 {
    let u = v.to_bits();
    f32::from_bits(u.wrapping_add(0x7fff + ((u >> 16) & 1)) & 0xffff0000)
}

fn dense_dot(kind: Kind, x: &[f32], row: &[u8]) -> f32 {
    if kind == Kind::Bf16 {
        let mut sum = 0.0f64;
        for (&v, w) in x.iter().zip(row.chunks_exact(2)) {
            let scale = f32::from_le_bytes([0, 0, w[0], w[1]]);
            sum += (v * scale) as f64;
        }
        return sum as f32;
    }
    let mut sums = [0.0f32; 16];
    for (vs, ws) in x.chunks_exact(16).zip(row.chunks_exact(64)) {
        for i in 0..16 {
            let a = f32::from_le_bytes([ws[4 * i], ws[4 * i + 1], ws[4 * i + 2], ws[4 * i + 3]]);
            sums[i] = quant::fma(vs[i], a, sums[i]);
        }
    }
    super::math::reduce16(sums)
}

pub(super) fn supported() -> bool {
    #[cfg(target_arch = "x86_64")]
    {
        use core::arch::x86_64::{__cpuid, __cpuid_count};
        crate::panel::wide_available()
            && __cpuid(1).ecx & ((1 << 12) | (1 << 29)) == (1 << 12) | (1 << 29)
            && __cpuid_count(7, 0).ebx & (1 << 31) != 0
    }
    #[cfg(not(target_arch = "x86_64"))]
    {
        false
    }
}

pub(super) struct Scratch {
    quant: quant::Input,
    input: Vec<f32>,
    crossing: Vec<u8>,
    routed: routed::Scratch,
    panels: Option<panels::Cache>,
    routers: Option<stream::Routers>,
    wide: bool,
    calls: usize,
}

impl Scratch {
    pub(super) fn new(wide: bool) -> Result<Self> {
        if wide && !supported() {
            return Err("VNNI unavailable");
        }
        Ok(Self {
            quant: quant::Input::new(),
            input: vec![0.; 8192],
            crossing: vec![0; 4 * 8192 * 2], // at most four BF16 injection rows
            routed: routed::Scratch::new(),
            panels: None,
            routers: None,
            wide,
            calls: 0,
        })
    }
    pub(super) fn prepare_exact(&mut self) -> Result<usize> {
        self.panels
            .as_mut()
            .ok_or("Q4 panels not prepared")?
            .prepare_exact()
    }
    pub(super) fn exact_size(&self) -> usize {
        self.panels.as_ref().map_or(0, panels::Cache::exact_size)
    }
    pub(super) fn calls(&self) -> usize {
        self.calls
    }
    pub(super) fn bind<'a, S: Source>(&'a mut self, src: &'a S) -> Bound<'a, S> {
        Bound {
            state: self,
            src,
            run: None,
        }
    }
}

pub(super) struct Bound<'a, S> {
    state: &'a mut Scratch,
    src: &'a S,
    pub(super) run: Option<&'a Run>,
}

fn rows(
    q: &quant::Input,
    wide: bool,
    kind: Kind,
    x: &[f32],
    b: &[u8],
    stride: usize,
    dst: &mut [f32],
) -> Result<bool> {
    if kind == Kind::F32 || kind == Kind::Bf16 {
        for (v, row) in dst.iter_mut().zip(b.chunks_exact(stride)) {
            *v = dense_dot(kind, x, row);
        }
        return Ok(false);
    }
    if wide {
        #[cfg(target_arch = "x86_64")]
        if crate::panel::with_wide_state(|| {
            for (v, row) in dst.iter_mut().zip(b.chunks_exact(stride)) {
                // SAFETY: Scratch::new checked CPUID, the live state guard
                // has enabled all required XCR0 bits, rows are complete.
                *v = unsafe { q.dot_vnni(row) };
            }
        }) {
            return Ok(true);
        }
        return Err("SIMD restore");
    }
    for (v, row) in dst.iter_mut().zip(b.chunks_exact(stride)) {
        *v = q.dot(row);
    }
    Ok(false)
}

// Preparation on the BSP ends before publishing the input to the APs.
fn prepare_q8(run: Option<&Run>, input: &mut quant::Input, x: &[f32]) -> Result<()> {
    let start = parallel::ticks();
    #[cfg(target_arch = "x86_64")]
    if let Some(r) = run.filter(|r| r.vector_input() && x.len() % 128 == 0) {
        let mut result = Err("Q4 input guard");
        r.local().guard(|| {
            // SAFETY: checked AVX-512F, AVX2 and F16C with saved wide state.
            result = unsafe { input.prepare_q8_vector(x) };
        })?;
        r.record_prepare(start);
        return result;
    }
    let result = input.prepare(x, false);
    if let Some(r) = run {
        r.record_prepare(start);
    }
    result
}

impl<S: Source> Weights for Bound<'_, S> {
    fn work(&self) -> Option<&Run> {
        self.run
    }
    fn projections<const N: usize>(
        &mut self,
        layer: usize,
        x: &[f32],
        outputs: [(&str, &mut [f32]); N],
    ) -> Result<()> {
        use parallel::Joint;
        let Some(run) = self.run.filter(|r| r.joint() != Joint::Separate) else {
            for (name, dst) in outputs {
                self.mv(layer, name, 0, x, dst)?;
            }
            return Ok(());
        };
        let start = parallel::ticks();
        let cache = self.state.panels.as_ref().ok_or("Q4 joint panels")?;
        let ts = outputs.each_ref().map(|(name, _)| lookup(layer, name));
        if ts.iter().any(Option::is_none) {
            return Err("Q4 joint matrix");
        }
        let ts = ts.map(Option::unwrap);
        let targets = outputs.map(|(_, dst)| dst);
        cache.projections(run, ts, x, &mut self.state.quant, targets)?;
        run.record_q8(ts[0].family(), start);
        Ok(())
    }
    fn q8_batch<const N: usize>(
        &mut self,
        layer: usize,
        name: &str,
        x: &[f32],
        q: &mut [quant::Input],
        out: &mut [super::decoder::prefill::Tile<N>],
        op: super::decoder::prefill::Batch,
    ) -> Result<()> {
        let run = self
            .run
            .filter(|r| r.supports_prefill())
            .ok_or("Q4 prefill CPU")?;
        let t = lookup(layer, name).ok_or("Q4 prefill tensor")?;
        let start = parallel::ticks();
        self.state
            .panels
            .as_ref()
            .ok_or("Q4 missing panels")?
            .project_batch(run, t, x, q, out, op)?;
        run.record_q8(t.family(), start);
        Ok(())
    }
    fn hc_batch(
        &mut self,
        layer: usize,
        name: &str,
        x: &[f32],
        q: &mut [quant::Input],
        workspace: &mut [super::decoder::prefill::Tile],
    ) -> Result<()> {
        let run = self.run.ok_or("Q4 HC workers")?;
        if !matches!(
            name,
            "hc_attn_down_inject.weight"
                | "hc_attn_up.weight"
                | "hc_ffn_down_inject.weight"
                | "hc_ffn_up.weight"
        ) {
            return Err("Q4 HC tensor name");
        }
        let t = lookup(layer, name).ok_or("Q4 HC tensor")?;
        let start = parallel::ticks();
        let cache = self.state.panels.as_ref().ok_or("Q4 HC missing panels")?;
        cache.mixer(run, self.src, t, x, q, workspace, &mut self.state.crossing)?;
        if t.kind == Kind::Q8 {
            run.record_q8(t.family(), start);
        } else {
            run.record(2, start);
        }
        run.record_mixer(t.kind == Kind::Q8, q.len());
        Ok(())
    }
    fn routed_group(
        &mut self,
        layer: usize,
        ids: &[super::moe::Selection],
        x: &[f32],
        out: &mut [f32],
    ) -> Result<()> {
        let run = self
            .run
            .filter(|r| r.experts() && r.expert_plan.group)
            .ok_or("Q4 grouped experts")?;
        let started = parallel::ticks();
        routed::grouped(&mut self.state.routed, self.src, run, layer, ids, x, out)?;
        run.record(4, started);
        Ok(())
    }
    fn routed(
        &mut self,
        layer: usize,
        ids: &[(usize, f32); 8],
        x: &[f32],
        out: &mut [f32],
    ) -> Result<bool> {
        let Some(run) = self.run.filter(|r| r.experts()) else {
            return Ok(false);
        };
        let started = parallel::ticks();
        routed::compute(&mut self.state.routed, self.src, run, layer, ids, x, out)?;
        if run.stream_q4().is_some() {
            run.record_stream(0, 24);
        }
        run.record(4, started);
        Ok(true)
    }
    fn mv(&mut self, l: usize, n: &str, e: usize, x: &[f32], out: &mut [f32]) -> Result<()> {
        let started = parallel::ticks();
        let t = lookup(l, n).ok_or("missing matrix")?;
        if e >= t.experts
            || x.len() != t.cols
            || x.len() % 16 != 0
            || out.len() != t.rows
            || t.kind == Kind::Iq4
            || x.len() > self.state.input.len()
        {
            return Err("matrix dimensions");
        }
        let state = &mut *self.state;
        let stride = t.bytes(t.cols)?;
        let mut start = t.start + stride * t.rows * e;
        let x = match t.kind {
            Kind::Q8 => {
                prepare_q8(self.run, &mut state.quant, x)?;
                x
            }
            Kind::Q4 => {
                state.quant.prepare(x, true)?;
                x
            }
            Kind::Bf16 => {
                let scratch = &mut state.input[..t.cols];
                for (a, &v) in scratch.iter_mut().zip(x) {
                    *a = bf16(v);
                }
                &scratch[..]
            }
            _ => x,
        };
        if let Some(run) = self
            .run
            .filter(|r| r.router16() && n == "ffn_gate_inp.weight")
        {
            state
                .routers
                .as_ref()
                .ok_or("Q4 routers not prepared")?
                .project(run, l, t, x, out)?;
            run.record_stream(1, 1);
            run.record(3, started);
            return Ok(());
        }
        let mut left = out;
        if let Some(run) = self
            .run
            .filter(|r| !n.starts_with("indexer.") && panels::enabled(r, t.kind))
        {
            let cache = state.panels.as_ref().ok_or("Q4 panels not prepared")?;
            let end = t.rows / 8 * 8;
            let (body, tail) = left.split_at_mut(end);
            cache.project(run, t, &state.quant, x, body)?;
            start += end * stride;
            left = tail;
        }
        while !left.is_empty() {
            let bytes = self.src.span(start).ok_or("short matrix")?;
            // Publish an entire contiguous span. Each worker separately
            // bounds its interrupt-masked sections to 128 KiB and 128 rows.
            let parallel = self.run.filter(|r| !r.base());
            let mut n = (bytes.len() / stride).min(left.len());
            if parallel.is_none() {
                n = n.min(group(stride));
            }
            let (n, data) = if n == 0 {
                let row = state.crossing.get_mut(..stride).ok_or("row size")?;
                copy_bytes(self.src, start, row)?;
                (1, &row[..])
            } else {
                (n, &bytes[..n * stride])
            };
            let (dst, rest) = left.split_at_mut(n);
            if let Some(run) = parallel {
                parallel_rows(run, &state.quant, t.kind, x, data, stride, dst)?;
            } else {
                let wide = rows(&state.quant, state.wide, t.kind, x, data, stride, dst)?;
                state.calls += wide as usize;
            }
            left = rest;
            start += n * stride;
        }
        if let Some(r) = self.run {
            if t.kind == Kind::Q8 {
                r.record_q8(t.family(), started);
                return Ok(());
            }
            r.record(
                match t.kind {
                    Kind::Q4 => 0,
                    Kind::Q8 => unreachable!(),
                    Kind::Bf16 => 2,
                    Kind::F32 => 3,
                    Kind::Iq4 => unreachable!(),
                },
                started,
            );
        }
        Ok(())
    }
    fn read(&self, l: usize, n: &str, at: usize, out: &mut [f32]) -> Result<()> {
        read(self.src, lookup(l, n).ok_or("missing tensor")?, at, out)
    }
    fn trace(&self, l: usize, n: &str, v: &[f32]) {
        self.src.trace(l, n, v);
    }
}

#[cfg(test)]
mod tests {
    use super::super::{D, LAYERS, VOCAB};
    use super::*;
    struct Sparse {
        start: usize,
        bytes: Vec<u8>,
        piece: usize,
    }
    impl Source for Sparse {
        fn span(&self, off: usize) -> Option<&[u8]> {
            let b = self.bytes.get(off.checked_sub(self.start)?..)?;
            Some(&b[..b.len().min(self.piece)])
        }
    }
    #[test]
    fn scalar_shapes_and_rounding() {
        assert_eq!(bf16(f32::from_bits(0x3f80_8000)).to_bits(), 0x3f80_0000);
        assert_eq!(bf16(f32::from_bits(0xbf81_8000)).to_bits(), 0xbf82_0000);
        assert_eq!(
            dense_dot(Kind::Bf16, &[1.; 16], &0x3fc0u16.to_le_bytes().repeat(16)),
            24.
        );
        assert_eq!(
            dense_dot(Kind::F32, &[1.; 16], &2f32.to_le_bytes().repeat(16)),
            32.
        );
        let t = lookup(18, "ffn_gate_inp_shexp.weight").unwrap();
        let mut src = Sparse {
            start: t.start,
            bytes: 1.5f32.to_le_bytes().repeat(D),
            piece: 97,
        };
        let mut s = Scratch::new(false).unwrap();
        let mut y = [0.];
        s.bind(&src)
            .mv(18, "ffn_gate_inp_shexp.weight", 0, &[1.; D], &mut y)
            .unwrap();
        assert_eq!(y, [3072.]);
        src.bytes.pop();
        assert!(s
            .bind(&src)
            .mv(18, "ffn_gate_inp_shexp.weight", 0, &[1.; D], &mut y)
            .is_err());
        assert!(s
            .bind(&src)
            .mv(18, "ffn_gate_inp_shexp.weight", 1, &[1.; D], &mut y)
            .is_err());
    }
    #[test]
    fn high_offsets_crossing_and_last_row() {
        let name = "per_layer_token_embd.weight";
        let t = lookup(LAYERS, name).unwrap();
        let off = (t.rows - 1) * 128;
        let (start, size) = t.range(off, 128).unwrap();
        assert!(off > u32::MAX as usize && start > u32::MAX as usize);
        assert_eq!(size, 72);
        let mut data = vec![0; 18];
        data[1] = 0x3c;
        let src = Sparse {
            start,
            bytes: data.repeat(4),
            piece: 11,
        };
        let mut out = [0.; 128];
        read(&src, t, off, &mut out).unwrap();
        assert_eq!(out, [-127.; 128]);
        for bad in [usize::MAX, off + 1, off - 1] {
            assert!(read(&src, t, bad, &mut out).is_err());
        }
        assert!(lookup(usize::MAX, name).is_none());
        assert!(lookup(0, name).is_none());
        let last = lookup(LAYERS, "output.weight").unwrap();
        assert_eq!(last.range((VOCAB - 1) * D, D).unwrap().1, 2176);
    }
    #[test]
    fn decoder_reads_the_expected_rows_per_position() {
        use super::super::decoder::Decoder;
        use core::cell::Cell;
        // Count the actual decoder calls without allocating the GGUF.
        // Validate each shape and file extent even for the last vocabulary ID.
        #[derive(Default)]
        struct Count {
            bytes: Cell<[usize; 5]>,
        }
        impl Count {
            fn add(&self, t: Tensor, offset: usize, len: usize) -> Result<()> {
                let (start, bytes) = t.range(offset, len)?;
                assert!(start + bytes <= super::super::TOTAL);
                let at = match t.kind {
                    Kind::Bf16 => 0,
                    Kind::F32 => 1,
                    Kind::Iq4 => 2,
                    Kind::Q4 => 3,
                    Kind::Q8 => 4,
                };
                let mut total = self.bytes.get();
                total[at] += bytes;
                self.bytes.set(total);
                Ok(())
            }
        }
        impl Weights for Count {
            fn mv(
                &mut self,
                l: usize,
                name: &str,
                e: usize,
                x: &[f32],
                dst: &mut [f32],
            ) -> Result<()> {
                let t = lookup(l, name).ok_or("missing matrix")?;
                assert_eq!((x.len(), dst.len()), (t.cols, t.rows), "{l} {name}");
                assert!(e < t.experts && t.cols <= 8192 && t.cols % 16 == 0);
                assert!(t.kind != Kind::Iq4 && t.bytes(t.cols)? <= 32768);
                dst.fill(0.0);
                self.add(t, e * t.cols * t.rows, t.cols * t.rows)
            }
            fn read(&self, l: usize, name: &str, at: usize, dst: &mut [f32]) -> Result<()> {
                let t = lookup(l, name).ok_or("missing tensor")?;
                assert_ne!(t.kind, Kind::Q4);
                dst.fill(0.0);
                self.add(t, at, dst.len())
            }
        }
        // experiments/2026-12-29-nuc-qwen-moe/header.log is derived
        // independently from the authenticated GGUF headers.
        let mut decoder = Decoder::new();
        let mut w = Count::default();
        for (token, project) in [(248045, false), (VOCAB as u32 - 1, true)] {
            let y = decoder.step(&mut w, token, project).unwrap();
            let mut expected = [354_484_224, 90_941_952, 1152, 566_231_040, 2_235_189_376];
            if !project {
                // The last HC mixer and LM head are skipped during prefill.
                for name in [
                    "output.weight",
                    "output_hc_down.weight",
                    "output_hc_up.weight",
                    "output_hc_norm.weight",
                ] {
                    let t = lookup(LAYERS, name).unwrap();
                    let at = match t.kind {
                        Kind::Bf16 => 0,
                        Kind::F32 => 1,
                        Kind::Q8 => 4,
                        _ => unreachable!(),
                    };
                    expected[at] -= t.bytes(t.rows * t.cols).unwrap();
                }
            }
            assert_eq!(y.len(), if project { VOCAB } else { 0 });
            assert_eq!(w.bytes.take(), expected);
        }
    }

    #[test]
    fn expert_255_does_not_alias_expert_zero() {
        let n = "ffn_down_exps.weight";
        let t = lookup(39, n).unwrap();
        let stride = t.bytes(512).unwrap();
        let src = Sparse {
            start: t.start + 255 * stride * D,
            bytes: vec![0; stride * D],
            piece: stride * 3 + 17,
        };
        let mut s = Scratch::new(false).unwrap();
        let mut y = [1.; D];
        let mut w = s.bind(&src);
        for e in [0, 256, usize::MAX] {
            assert!(w.mv(39, n, e, &[1.; 512], &mut y).is_err());
        }
        w.mv(39, n, 255, &[1.; 512], &mut y).unwrap();
        assert_eq!(y, [0.; D]);
    }
}

impl Scratch {
    pub(super) fn compare(
        &mut self,
        k: bool,
        x: &[f32],
        data: &[u8],
        stride: usize,
    ) -> Result<usize> {
        let kind = if k { Kind::Q4 } else { Kind::Q8 };
        self.quant.prepare(x, k)?;
        let mut a = [0f32; 8];
        let mut b = [0f32; 8];
        rows(&self.quant, false, kind, x, data, stride, &mut a)?;
        rows(&self.quant, self.wide, kind, x, data, stride, &mut b)?;
        if a.iter()
            .zip(b)
            .any(|(&u, v)| !u.is_finite() || u.to_bits() != v.to_bits())
        {
            return Err("dot mismatch");
        }
        Ok(a.len())
    }
}

fn group(stride: usize) -> usize {
    128.min((128 << 10) / stride)
}

// The protected work is bounded independently of AP dispatch. Only
// explicitly selected single-position expert plans may use the larger cap.
fn quant_rows(
    lane: &Lane,
    fast: bool,
    q: &quant::Input,
    data: &[u8],
    stride: usize,
    dst: &mut [f32],
) -> Result<()> {
    if stride == 0 || stride > 128 << 10 || dst.len().checked_mul(stride) != Some(data.len()) {
        return Err("Q4 quant extent");
    }
    #[cfg(target_arch = "x86_64")]
    if lane.wide() {
        let expert = fast && q.direct_shape();
        let direct = expert && lane.direct_q4();
        let n = if expert {
            lane.single_rows(stride)
        } else {
            group(stride)
        };
        for (v, b) in dst.chunks_mut(n).zip(data.chunks(n * stride)) {
            lane.guard(|| {
                // SAFETY: each processor checked VNNI, F16C and FMA;
                // rows are complete and matched to the prepared input.
                if direct {
                    // SAFETY: direct_q4 additionally requires AVX-512BW on
                    // each worker and the 512/2048-column GGUF layout.
                    unsafe { q.q4_direct(b, stride, v) }
                } else if fast {
                    unsafe { q.batch(b, stride, v) }
                } else {
                    for (a, r) in v.iter_mut().zip(b.chunks_exact(stride)) {
                        *a = unsafe { q.dot_vnni(r) };
                    }
                }
            })?;
        }
        return Ok(());
    }
    let _ = (lane, fast);
    for (a, r) in dst.iter_mut().zip(data.chunks_exact(stride)) {
        *a = q.dot(r);
    }
    Ok(())
}

fn parallel_rows(
    run: &Run,
    q: &quant::Input,
    kind: Kind,
    x: &[f32],
    b: &[u8],
    stride: usize,
    dst: &mut [f32],
) -> Result<()> {
    let fast = run.fast_quant();
    let dense = run.fast_dense();
    if stride == 0 || stride > 128 << 10 || dst.len().checked_mul(stride) != Some(b.len()) {
        return Err("Q4 job extent");
    }
    run.split(dst, 1, |lane, first, y| {
        let data = &b[first * stride..][..y.len() * stride];
        if matches!(kind, Kind::Q4 | Kind::Q8) {
            return quant_rows(lane, fast, q, data, stride, y);
        }
        #[cfg(target_arch = "x86_64")]
        if dense {
            let n = group(stride);
            for (v, words) in y.chunks_mut(n).zip(data.chunks(n * stride)) {
                // SAFETY: matched columns and row lengths, assigned CPU
                // supports AVX512F and FMA and its guard enables all lanes.
                lane.guard(|| unsafe {
                    super::dense::batch(kind == Kind::Bf16, x, words, stride, v)
                })?;
            }
            return Ok(());
        }
        let _ = dense;
        for (value, r) in y.iter_mut().zip(data.chunks_exact(stride)) {
            *value = dense_dot(kind, x, r);
        }
        Ok(())
    })
}

/// One non-multiple tile for each layout. Every worker gets full vector
/// tiles as well as a tail. No GGUF bytes are needed for this probe.
pub(super) fn probe(run: &Run) -> Result<usize> {
    let mut seed = 0x46_2107_u32;
    let mut random = || {
        seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
        (seed >> 24) as u8
    };
    let mut q = quant::Input::new();
    let mut checked = 0;
    for kind in [Kind::Q8, Kind::Q4, Kind::F32, Kind::Bf16] {
        for cols in [256, 2048] {
            let t = Tensor {
                kind,
                start: 0,
                cols,
                rows: 37,
                experts: 1,
            };
            let stride = t.bytes(cols)?;
            let mut x = vec![0f32; cols];
            for a in &mut x {
                *a = random() as i8 as f32 / 37.;
                if kind == Kind::Bf16 {
                    *a = bf16(*a);
                }
            }
            let mut bytes = vec![0u8; 1 + t.rows * stride];
            let b = &mut bytes[1..];
            match kind {
                Kind::Q8 | Kind::Q4 => {
                    let q4 = kind == Kind::Q4;
                    q.prepare(&x, q4)?;
                    for blk in b.chunks_exact_mut(if q4 { 144 } else { 34 }) {
                        for v in &mut *blk {
                            *v = random();
                        }
                        blk[1] = (blk[1] & 0x8f) | 0x20;
                        if q4 {
                            blk[3] = 0x20 + (blk[3] & 15);
                        }
                    }
                }
                Kind::F32 | Kind::Bf16 => {
                    let width = stride / cols;
                    for v in b.chunks_exact_mut(width) {
                        let w = random() as i8 as f32 / 73.;
                        v.copy_from_slice(&w.to_le_bytes()[4 - width..]);
                    }
                }
                _ => unreachable!(),
            }
            let mut expected = vec![0.; t.rows];
            let mut got = vec![f32::NAN; t.rows];
            rows(&q, false, kind, &x, b, stride, &mut expected)?;
            parallel_rows(run, &q, kind, &x, b, stride, &mut got)?;
            if expected
                .iter()
                .zip(&got)
                .any(|(&a, &v)| !a.is_finite() || a.to_bits() != v.to_bits())
            {
                return Err(match kind {
                    Kind::Q4 => "Q4 K rows",
                    Kind::Q8 => "Q4 Q8 rows",
                    Kind::F32 => "Q4 F32 rows",
                    _ => "Q4 BF16 rows",
                });
            }
            checked += got.len();
        }
    }
    Ok(checked)
}

#[test]
fn split_rows_and_odd_tiles() {
    for mode in ["rows", "cached", "dense", "quant", "experts"] {
        for width in [1, 2, 4] {
            let run = Run::new(mode, width, supported()).unwrap();
            assert_eq!(probe(&run), Ok(296));
            let stats = run.stats();
            assert_eq!(stats.work.iter().sum::<usize>(), 296);
            assert_eq!(stats.jobs, if width == 1 { 0 } else { 8 });
            run.validate().unwrap();
        }
    }
}

//! Qwen4-35B-A3B, pinned text-only GGUF, one active sequence.
//! The host tokenizes the input and decodes token pieces. This module owns
//! every layer, the recurrent states, the KV cache and greedy selection.
use alloc::{vec, vec::Vec};
mod attention;
mod decoder;
pub use decoder::{
    checkpoint::Checkpoint,
    prefill::{Prefill, Verified},
    prefix::Template,
};
mod dense;
mod draft;
pub use draft::Draft;
mod parallel;
pub use parallel::{InputPlan, Run, Stats, Tuning};
mod gdn;
mod hc;
mod math;
mod moe;
mod ordered;
mod portable;
mod quant;
mod rank;
mod rounding;
mod store;

pub use store::Source;
type Result<T> = core::result::Result<T, &'static str>;
const D: usize = 2048;
pub const VOCAB: usize = 248320;
const LAYERS: usize = 40;
pub const MAX_CTX: usize = 32_768;
pub const MAX_OUTPUT: usize = 1024;
pub const DENSE_CTX: usize = attention::DENSE_CTX;
pub const FILES: [usize; 3] = [10948032, 27989660224, 4897230240];
pub const TOTAL: usize = FILES[0] + FILES[1] + FILES[2];
pub const CHUNK: usize = 64 << 20;
pub const COUNT: usize = TOTAL.div_ceil(CHUNK);

pub fn page_len(i: usize) -> Option<usize> {
    (i < COUNT).then(|| CHUNK.min(TOTAL - i * CHUNK))
}

trait Weights {
    fn work(&self) -> Option<&Run> {
        None
    }
    /// Independent output matrices with one common input. Only the Q8
    /// backend can opt into sharing. All other paths keep the same order.
    fn projections<const N: usize>(
        &mut self,
        layer: usize,
        x: &[f32],
        outputs: [(&str, &mut [f32]); N],
    ) -> Result<()> {
        for (name, dst) in outputs {
            self.mv(layer, name, 0, x, dst)?;
        }
        Ok(())
    }
    fn q8_batch<const N: usize>(
        &mut self,
        _layer: usize,
        _name: &str,
        _x: &[f32],
        _q: &mut [quant::Input],
        _out: &mut [decoder::prefill::Tile<N>],
        _op: decoder::prefill::Batch,
    ) -> Result<()> {
        Err("Q4 prefill unsupported")
    }
    /// One projection from the grouped residual mixer. The workspace
    /// holds the tile-major output, followed by any BF16 input scratch.
    fn hc_batch(
        &mut self,
        _layer: usize,
        _name: &str,
        _x: &[f32],
        _q: &mut [quant::Input],
        _workspace: &mut [decoder::prefill::Tile],
    ) -> Result<()> {
        Err("Q4 HC batch unavailable")
    }
    fn routed_group(
        &mut self,
        _layer: usize,
        _ids: &[moe::Selection],
        _x: &[f32],
        _out: &mut [f32],
    ) -> Result<()> {
        Err("Q4 grouped expert backend")
    }
    fn routed(
        &mut self,
        _layer: usize,
        _ids: &[(usize, f32); 8],
        _x: &[f32],
        _out: &mut [f32],
    ) -> Result<bool> {
        Ok(false)
    }
    fn mv(
        &mut self,
        layer: usize,
        name: &str,
        expert: usize,
        input: &[f32],
        output: &mut [f32],
    ) -> Result<()>;
    /// Offsets count tensor elements, not bytes. Global tensors use layer 40.
    fn read(&self, layer: usize, name: &str, offset: usize, output: &mut [f32]) -> Result<()>;
    fn trace(&self, _layer: usize, _label: &str, _values: &[f32]) {}
}

pub struct Runtime {
    decoder: decoder::Decoder,
    scratch: store::Scratch,
    group: Option<decoder::prefill::Group>,
    spec: Option<decoder::prefill::Verification>,
}

pub struct Prediction<'a> {
    pub ids: [u32; 2],
    pub logits: &'a [f32],
}

impl Runtime {
    pub fn new(wide: bool) -> Result<Self> {
        let scratch = store::Scratch::new(wide)?;
        Ok(Self {
            decoder: decoder::Decoder::new(),
            group: None,
            spec: None,
            scratch,
        })
    }
    pub fn reset(&mut self) {
        self.decoder.reset();
    }
    /// A standalone request has a known upper bound on its final position.
    pub fn reset_for(&mut self, q: &Question) {
        if q.needs_index() {
            self.reset_indexed();
        } else {
            self.reset();
        }
    }
    /// Use for every reusable conversation, including a short first turn.
    /// A later turn can need pooled keys from the very first input position.
    /// Query projection and selection still start only after DENSE_CTX.
    pub fn reset_indexed(&mut self) {
        self.reset();
        self.decoder.enable_index();
    }
    /// Prepare only immutable Q8 and BF16 matrix views of the pinned GGUF.
    /// The EFI never changes its resident model while this runtime exists.
    pub fn prepare_panels(&mut self, src: &impl Source) -> Result<(usize, usize)> {
        let info = self.scratch.prepare_panels(src)?;
        self.group.get_or_insert_with(decoder::prefill::Group::new);
        Ok(info)
    }

    pub fn panel_info(&self) -> Option<(usize, usize)> {
        self.scratch.panel_info()
    }

    /// Cache only weights derived from this runtime's immutable resident shards.
    pub fn prepare_stream(&mut self, src: &impl Source, experts: bool) -> Result<(usize, usize)> {
        self.scratch.prepare_stream(src, experts)
    }
    pub fn stream_info(&self) -> (usize, usize) {
        self.scratch.stream_info()
    }

    pub fn prepare_line(&mut self) -> Result<usize> {
        self.scratch.prepare_line()
    }
    pub fn line_bytes(&self) -> usize {
        self.scratch.line_bytes()
    }

    pub fn prepare_exact(&mut self) -> Result<usize> {
        self.scratch.prepare_exact()
    }
    pub fn exact_size(&self) -> usize {
        self.scratch.exact_size()
    }
    pub fn vector_calls(&self) -> usize {
        self.scratch.calls()
    }

    pub fn forward(
        &mut self,
        src: &impl Source,
        token: u32,
        project: bool,
    ) -> Result<Option<Prediction<'_>>> {
        self.forward_with(src, token, project, None)
    }

    pub fn forward_with(
        &mut self,
        src: &impl Source,
        piece: u32,
        project: bool,
        run: Option<&Run>,
    ) -> Result<Option<Prediction<'_>>> {
        let start = parallel::ticks();
        let mut weights = self.scratch.bind(src);
        weights.run = run;
        let scores = self.decoder.step(&mut weights, piece, project)?;
        if let Some(r) = run {
            r.record_total(start);
        }
        if project {
            Ok(Some(Prediction {
                ids: if run.is_some_and(Run::arith) {
                    // step has validated the entire vocab before committing.
                    ordered::top(scores)?
                } else {
                    decoder::best_two(scores)?
                },
                logits: scores,
            }))
        } else {
            Ok(None)
        }
    }
}

/// Synthetic blocks exercise signed bytes, scales, minima and cross-lane
/// reductions before the host sends a large model. No data is supplied by
/// the peer. Hardware compares the guarded VNNI path with scalar FP32.
pub fn check(wide: bool) -> Result<usize> {
    #[cfg(target_os = "uefi")]
    let run = Run::new("base", 1, wide)?;
    let mut scratch = store::Scratch::new(wide)?;
    let mut x = vec![0.0f32; 8192];
    let mut data = vec![0u8; 8192 / 32 * 34 * 8];
    let mut seed = 0x9345_72b1u32;
    let mut next = || {
        seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
        (seed >> 24) as u8
    };
    let mut checked = 0;
    for k in [false, true] {
        for width in [256, 512, 2048, 4096, 8192] {
            for v in &mut x[..width] {
                *v = (next() as i8) as f32 / 37.;
            }
            let (block, bytes) = if k { (256, 144) } else { (32, 34) };
            let stride = width / block * bytes;
            let batch = &mut data[..stride * 8];
            for b in batch.chunks_exact_mut(bytes) {
                for a in &mut *b {
                    *a = next();
                }
                b[1] = 0x28 + (b[1] & 15);
                if k {
                    b[3] = 0x20 + (b[3] & 15);
                }
            }
            checked += scratch.compare(k, &x[..width], batch, stride)?;
        }
    }
    #[cfg(target_os = "uefi")]
    run.validate()?;
    Ok(checked)
}

#[derive(Debug, PartialEq)]
pub struct Question {
    pub tokens: Vec<u32>,
    pub limit: usize,
    pub scores: bool,
}

impl Question {
    pub fn needs_index(&self) -> bool {
        self.tokens.len() + self.limit - 1 > DENSE_CTX
    }
    /// Parse the part after Q4 ASK. Never allocate by an untrusted count.
    pub fn parse(s: &str) -> Option<Self> {
        let mut args = s.split(' ');
        let limit = args.next()?.parse::<usize>().ok()?;
        if !(1..=MAX_OUTPUT).contains(&limit) {
            return None;
        }
        let scores = match args.next()? {
            "0" => false,
            "1" => true,
            _ => return None,
        };
        let mut tokens = Vec::new();
        for v in args {
            let piece = v.parse::<u32>().ok()?;
            if piece as usize >= VOCAB || tokens.len() + limit > MAX_CTX {
                return None;
            }
            tokens.push(piece);
        }
        (!tokens.is_empty()).then_some(Self {
            tokens,
            limit,
            scores,
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn whole_file_accounting_and_prompt_limits() {
        assert_eq!(
            (0..COUNT).map(|i| page_len(i).unwrap()).sum::<usize>(),
            32897838496
        );
        assert_eq!(page_len(64), Some(CHUNK));
        assert_eq!(page_len(COUNT), None);
        assert_eq!(page_len(usize::MAX), None);
        for bad in [
            "",
            "0 1 5",
            "1025 0 5",
            "2 0",
            "2 1 248320",
            "2 2 5",
            "1 0 0  5",
            "8 0 -1",
            "1 1 4294967296",
        ] {
            assert!(Question::parse(bad).is_none());
        }
        let q = Question::parse("1 1 0 248319").unwrap();
        assert!(q.scores && q.tokens == [0, 248319]);
        assert!(Question::parse("1024 0 5").is_some());
        assert!(!Question::parse(&format!("1024 0{}", " 1".repeat(1028)))
            .unwrap()
            .needs_index());
        assert!(Question::parse(&format!("1024 0{}", " 1".repeat(1029)))
            .unwrap()
            .needs_index());
        let full = " 248319".repeat(MAX_CTX);
        assert!(Question::parse(&format!("1 1{full}")).is_some());
        assert!(Question::parse(&format!("2 1{full}")).is_none());
        assert_eq!(check(false), Ok(80));
        if store::supported() {
            assert_eq!(check(true), Ok(80));
        }
    }
}

pub fn wide_available() -> bool {
    store::supported()
}
pub fn end_token(id: u32) -> bool {
    matches!(id, 248044 | 248046 | 248063..=248065)
}

/// Verify the two Q8 orders or time a sequential read with the same guards.
pub fn line_probe(run: &Run, task: &str, shape: &mut [u64; 5]) -> Result<u64> {
    if task == "line-lite" {
        ordered::probe()?;
    }
    let n = store::q8_probe::check_line(run, task, shape)?;
    run.validate()?;
    Ok(n)
}

/// Compare ordered BF16 accumulation with a scalar, double-sum reference.
pub fn exact_probe(run: &Run, small: bool) -> Result<u64> {
    let n = store::exact_probe(run, small)?;
    run.validate()?;
    Ok(n)
}

/// Compare selected expert dots and compact router rows with scalar values.
pub fn stream_probe(run: &Run, small: bool) -> Result<u64> {
    let n = store::decode_probe::compare(run, small, true)?;
    run.validate()?;
    Ok(n)
}

/// Check single-position kernels before the model is loaded.
pub fn decode_probe(run: &Run, small: bool) -> Result<u64> {
    store::decode_probe::check(run, small)
}

/// Verify split rows, repeated guard entry, and concurrent routed experts.
pub fn page_probe(run: &Run) -> Result<u64> {
    if !run.experts() {
        return Err("Q4 page probe mode");
    }
    let n = store::pages::check(run)?;
    run.validate()?;
    Ok(n as u64)
}

/// Validate different-sized projection groups across split slabs.
pub fn joint_probe(run: &Run) -> Result<u64> {
    store::joint_probe(run)
}

/// Compare every Q8 result to the scalar oracle before model upload.
pub fn q8_probe(run: &Run, bench: bool, shape: &mut [u64; 5]) -> Result<u64> {
    let count = store::q8_probe::check(run, bench, shape)?;
    run.validate()?;
    Ok(count)
}

/// Compare signed Q8_K inputs and grouped expert products to the
/// existing scalar computations. No model data is required.
pub fn expert_probe(run: &Run, positions: usize) -> Result<u64> {
    let count = match positions {
        0 => store::check_k(run)?,
        2 | 4 => store::check_group(run, positions)?,
        _ => return Err("Q4 expert probe shape"),
    };
    run.validate()?;
    Ok(count as u64)
}

/// Verify batched HC columns against the scalar math before model upload.
pub fn mixer_probe(run: &Run, small: bool) -> Result<u64> {
    let count = store::pages::check_mixer(run, small)?;
    run.validate()?;
    Ok(count as u64)
}

/// Verify the grouped prompt kernels before model upload. Timed probes
/// change only the order of the two kernels within each shape.
pub fn block_probe(run: &Run, reverse: Option<bool>, shape: &mut [u64; 5]) -> Result<u64> {
    let count = store::q8_probe::check_blocks(run, reverse, shape)?;
    run.validate()?;
    Ok(count)
}

/// Verify the two shared QKVZ projections before accepting model data.
pub fn prefill_probe(run: &Run) -> Result<u64> {
    let n = store::pages::prefill(run)?;
    run.validate()?;
    Ok(n as u64)
}

/// Exercise only synthetic local matrices, before a model can be uploaded.
pub fn input_probe() -> Result<usize> {
    let mut run = Run::new("nt-ar-bc-du16-tvfast", 4, wide_available())?;
    let mut checked = 0;
    for plan in ["16 0", "16 63"] {
        run.input_plan(InputPlan::parse(plan).ok_or("Q4 input plan")?);
        checked += store::q8_probe::input_groups(&run)?;
        checked += store::pages::check_mixer(&run, true)?;
    }
    checked += store::check_stream_pair(&run)?;
    run.validate()?;
    if run.input_counts() != [12, 0, 24] || checked != 5760 {
        return Err("Q4 input probe coverage");
    }
    Ok(checked)
}

/// Verify the learned index independently of main attention and projection.
pub fn qsa_probe(run: &Run, len: usize) -> Result<u64> {
    let ticks = attention::check_qsa(run, len)?;
    run.validate()?;
    Ok(ticks)
}

/// Matrix (None), recurrent (0), or causal attention (1..=MAX_CTX) probe.
pub fn probe(run: &Run, length: Option<usize>) -> Result<u64> {
    let value = match length {
        None => store::probe(run)? as u64,
        Some(0) => gdn::probe(run)?,
        Some(n) if n <= MAX_CTX => attention::probe(run, n)?,
        _ => return Err("Q4 probe length"),
    };
    run.validate()?;
    Ok(value)
}

/// Compare independent activation inputs on all four workers, including
/// rare rounding keys, mixed fallback blocks, signed zeros and a short tail.
pub fn activation_probe(run: &Run) -> Result<u64> {
    const N: usize = 257;
    if !run.vector_gate() {
        return Err("Q4 activation mode");
    }
    run.split(&mut [(); 4], 1, |lane, first, part| {
        for i in first..first + part.len() {
            let mut seed = (i + 1) as u32;
            let mut src: [f32; N] = core::array::from_fn(|_| {
                seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
                seed as i32 as f32 * (8. / 2147483648.)
            });
            src[..16].copy_from_slice(&[
                0.,
                -0.,
                -f32::from_bits(0x409b38c5),
                -f32::from_bits(0xbab1a5c7),
                80.,
                -80.,
                -f32::from_bits(1),
                f32::from_bits(1),
                81.,
                -90.,
                -104.,
                105.,
                -89.,
                -87.7,
                12.,
                -12.,
            ]);
            for kind in 0..3 {
                let mut a = src;
                let mut b = src;
                match kind {
                    0 => {
                        for v in &mut a {
                            *v = math::sigmoid(*v);
                        }
                        math::sigmoid_batch(lane, &mut b)?;
                    }
                    1 => {
                        for v in &mut a {
                            *v = math::silu(*v);
                        }
                        math::silu_batch(lane, &mut b)?;
                    }
                    _ => {
                        math::softmax(&mut a);
                        math::softmax_batch(lane, &mut b)?;
                    }
                }
                if !a.iter().zip(&b).all(|(u, v)| u.to_bits() == v.to_bits()) {
                    return Err(match kind {
                        0 => "Q4 sigmoid bits",
                        1 => "Q4 SiLU bits",
                        _ => "Q4 softmax bits",
                    });
                }
            }
        }
        Ok(())
    })?;
    run.validate()?;
    Ok((N * 4 * 3) as u64)
}
#[cfg(test)]
#[test]
fn compare_activation_lanes() {
    for name in ["fast", "pfast", "p8fast", "p16fast", "rfast"] {
        let r = Run::new(name, 4, wide_available()).unwrap();
        assert_eq!(activation_probe(&r), Ok(3084));
        assert_eq!(r.stats().work, [1; 4]);
        assert_eq!(r.experts(), name != "rfast");
        assert_eq!(r.panel8(), matches!(name, "pfast" | "p8fast" | "rfast"));
        assert_eq!(r.panel16(), matches!(name, "pfast" | "p16fast" | "rfast"));
    }
}

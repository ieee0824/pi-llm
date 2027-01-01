//! Optional RAM-only derived views for single-position MoE workloads.
//! Original GGUF and batched prefill remain available for comparisons.
use super::{
    copy_bytes, lookup,
    quant::{
        stream::{self, ROWS},
        Input,
    },
    routed,
    tiles::Slab,
    Kind, Lane, Result, Run, Scratch, Source, Tensor,
};
use crate::qwen4::{D, LAYERS};
use alloc::vec::Vec;

const E: usize = 256;
const GROUP: usize = 16; // one slab, about 9.25 MiB
const PACKED: usize = 256 * stream::BLOCK;
const SOURCE: usize = 576 * 1024;
const ROUTER: usize = E * D * 2;
const OOM: &str = "Q4 stream memory";

pub(super) struct Experts(Vec<Slab>);
pub(super) struct Routers(Vec<Slab>);

impl Scratch {
    pub(in crate::qwen4) fn stream_info(&self) -> (usize, usize) {
        (
            self.routers.as_ref().map_or(0, |v| v.0.len() * ROUTER),
            self.routed
                .packed
                .as_ref()
                .map_or(0, |v| v.0.len() * GROUP * PACKED),
        )
    }
    pub(in crate::qwen4) fn prepare_stream(
        &mut self,
        src: &impl Source,
        experts: bool,
    ) -> Result<(usize, usize)> {
        if !self.wide || self.panels.is_none() {
            return Err("Q4 stream needs panels");
        }
        // Build off to the side. A failed allocation or layout check frees
        // the entire new view without invalidating other prepared views.
        if experts {
            if self.routed.packed.is_none() {
                self.routed.packed = Some(Experts::new(src)?);
            }
        } else if self.routers.is_none() {
            self.routers = Some(Routers::new(src)?);
        }
        Ok(self.stream_info())
    }
}

fn read<'a>(
    src: &'a impl Source,
    at: usize,
    len: usize,
    scratch: &'a mut Vec<u8>,
) -> Result<&'a [u8]> {
    if let Some(bytes) = src.span(at).and_then(|b| b.get(..len)) {
        return Ok(bytes);
    }
    if scratch.len() < len {
        scratch
            .try_reserve_exact(len - scratch.len())
            .map_err(|_| OOM)?;
        scratch.resize(len, 0);
    }
    copy_bytes(src, at, &mut scratch[..len])?;
    Ok(&scratch[..len])
}

impl Experts {
    fn new(src: &impl Source) -> Result<Self> {
        let mut slabs = Vec::new();
        let mut crossing = Vec::new();
        slabs
            .try_reserve_exact(LAYERS * 3 * (E / GROUP))
            .map_err(|_| OOM)?;
        for l in 0..LAYERS {
            for t in routed::matrices(l)? {
                let elems = t.rows * t.cols;
                if t.experts != E
                    || t.bytes(elems)? != SOURCE
                    || stream::stride(t.cols)? * t.rows != PACKED
                {
                    return Err("Q4 packed expert shape");
                }
                for base in (0..E).step_by(GROUP) {
                    let mut slab = Slab::new(GROUP, PACKED)?;
                    for (i, b) in slab.bytes_mut().chunks_exact_mut(PACKED).enumerate() {
                        let (at, n) = t.range((base + i) * elems, elems)?;
                        stream::pack(read(src, at, n, &mut crossing)?, t.cols, b)?;
                    }
                    slabs.push(slab);
                }
            }
        }
        Ok(Self(slabs))
    }

    pub(super) fn matrix(&self, l: usize, which: usize, id: usize) -> Result<&[u8]> {
        if l >= LAYERS || which >= 3 || id >= E {
            return Err("Q4 packed expert index");
        }
        let slab = self
            .0
            .get((3 * l + which) * (E / GROUP) + id / GROUP)
            .ok_or("Q4 packed expert missing")?;
        let at = id % GROUP * PACKED;
        slab.bytes()
            .get(at..at + PACKED)
            .ok_or("Q4 packed expert extent")
    }
}

pub(super) fn expert_rows(
    lane: &Lane,
    q: &Input,
    data: &[u8],
    stride: usize,
    out: &mut [f32],
    word: bool,
) -> Result<()> {
    if out.is_empty()
        || out.len() % ROWS != 0
        || (stream::stride(512) != Ok(stride) && stream::stride(2048) != Ok(stride))
        || out.len().checked_mul(stride) != Some(data.len())
    {
        return Err("Q4 expert tile size");
    }
    #[cfg(target_arch = "x86_64")]
    {
        if !q.stream_shape(stride) || !lane.direct_q4() {
            return Err("Q4 expert tile input");
        }
        let rows = lane.single_rows(stride) / ROWS * ROWS;
        for (src, y) in data.chunks(rows * stride).zip(out.chunks_mut(rows)) {
            lane.guard(|| {
                // SAFETY: BW verified on each lane, full 16-row tiles and a
                // matching Q8_K input. No allocation or job inside the guard.
                unsafe {
                    if word {
                        q.stream::<true>(src, y)
                    } else {
                        q.stream::<false>(src, y)
                    }
                }
            })?;
        }
        Ok(())
    }
    #[cfg(not(target_arch = "x86_64"))]
    {
        let _ = (lane, q, word);
        Err("Q4 stream needs x86")
    }
}

pub(super) fn expert_pair(
    lane: &Lane,
    q: [&Input; 2],
    data: &[u8],
    stride: usize,
    dst: [&mut [f32]; 2],
    word: bool,
) -> Result<()> {
    let [a, b] = dst;
    if a.is_empty()
        || a.len() != b.len()
        || a.len() % ROWS != 0
        || (stream::stride(512) != Ok(stride) && stream::stride(2048) != Ok(stride))
        || a.len().checked_mul(stride) != Some(data.len())
    {
        return Err("Q4 expert packed pair extent");
    }
    #[cfg(target_arch = "x86_64")]
    {
        if !q.iter().all(|v| v.stream_shape(stride)) || !lane.wide() || !lane.direct_q4() {
            return Err("Q4 expert packed pair input");
        }
        let rows = lane.single_rows(stride) / (2 * ROWS) * ROWS;
        if rows == 0 {
            return Err("Q4 expert packed pair budget");
        }
        for ((src, y), z) in data
            .chunks(rows * stride)
            .zip(a.chunks_mut(rows))
            .zip(b.chunks_mut(rows))
        {
            lane.guard(|| {
                // SAFETY: complete matching tiles and two non-aliased outputs.
                // Charge each position the full tile even with shared loads.
                unsafe {
                    if word {
                        Input::stream_tiles::<true, 2>(q, src, [y, z])
                    } else {
                        Input::stream_tiles::<false, 2>(q, src, [y, z])
                    }
                }
            })?;
        }
        Ok(())
    }
    #[cfg(not(target_arch = "x86_64"))]
    {
        let _ = (lane, q, word);
        Err("Q4 stream needs x86")
    }
}

fn compact(src: &[u8], out: &mut [u8]) -> Result<()> {
    if out.len() % 2 != 0 || out.len().checked_mul(2) != Some(src.len()) {
        return Err("router extent");
    }
    // Reject even one changed low bit. Never round a live F32 coefficient.
    let mut low = 0u16;
    for (x, y) in src.chunks_exact(4).zip(out.chunks_exact_mut(2)) {
        low |= u16::from_le_bytes([x[0], x[1]]);
        y.copy_from_slice(&x[2..]);
    }
    if low == 0 {
        Ok(())
    } else {
        Err("router is not losslessly representable")
    }
}

impl Routers {
    fn new(src: &impl Source) -> Result<Self> {
        let mut slabs = Vec::new();
        let mut crossing = Vec::new();
        slabs.try_reserve_exact(LAYERS).map_err(|_| OOM)?;
        for l in 0..LAYERS {
            let t = lookup(l, "ffn_gate_inp.weight").ok_or("router missing")?;
            if (t.kind, t.rows, t.cols, t.experts) != (Kind::F32, E, D, 1) {
                return Err("router shape");
            }
            let mut slab = Slab::new(E, 2 * D)?;
            compact(
                read(src, t.start, 2 * ROUTER, &mut crossing)?,
                slab.bytes_mut(),
            )?;
            slabs.push(slab);
        }
        Ok(Self(slabs))
    }
    pub(super) fn project(
        &self,
        run: &Run,
        l: usize,
        t: Tensor,
        x: &[f32],
        out: &mut [f32],
    ) -> Result<()> {
        if lookup(l, "ffn_gate_inp.weight") != Some(t) {
            return Err("router identity");
        }
        router_rows(run, self.0.get(l).ok_or("router layer")?.bytes(), x, out)
    }
}

pub(super) fn router_rows(run: &Run, data: &[u8], x: &[f32], out: &mut [f32]) -> Result<()> {
    if x.len() != D || out.len() != E || data.len() != ROUTER {
        return Err("router dimensions");
    }
    #[cfg(target_arch = "x86_64")]
    {
        run.split(out, 1, |lane, start, y| {
            let rows = (lane.single_rows(2 * D) / 8) * 8;
            let bytes = &data[2 * D * start..][..2 * D * y.len()];
            for (b, dst) in bytes.chunks(rows * 2 * D).zip(y.chunks_mut(rows)) {
                // SAFETY: 256 rows split evenly over 4 lanes, each division
                // into rows is an integral multiple of eight.
                lane.guard(|| unsafe { crate::qwen4::dense::router16(x, b, dst) })?;
            }
            Ok(())
        })
    }
    #[cfg(not(target_arch = "x86_64"))]
    {
        let _ = run;
        Err("Q4 compact router needs x86")
    }
}

pub(super) fn probe_router(run: &Run, small: bool) -> Result<usize> {
    use super::{decode_probe::check_bits, dense_dot, parallel::ticks, parallel_rows};
    use alloc::vec;
    let mut src = Slab::new(E, 4 * D)?;
    let mut dst = Slab::new(E, 2 * D)?;
    let mut seed = 0xb8ad_4321u32;
    for (i, word) in src.bytes_mut().chunks_exact_mut(4).enumerate() {
        seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
        let high = if i % 29 == 0 {
            0x8000
        } else {
            ((seed >> 16) as u16 & 0x837f) | 0x3c00
        };
        word[2..].copy_from_slice(&high.to_le_bytes());
    }
    compact(src.bytes(), dst.bytes_mut())?;
    let x: Vec<_> = (0..D)
        .map(|i| ((i * 31 % 521) as f32 - 266.) / 137.)
        .collect();
    let expected: Vec<_> = src
        .bytes()
        .chunks_exact(4 * D)
        .map(|r| dense_dot(Kind::F32, &x, r).to_bits())
        .collect();
    let mut out = vec![f32::NAN; E];
    let q = Input::new();
    let n = if small { 1 } else { 32 };
    for _ in 0..n {
        let start = ticks();
        if run.router16() {
            router_rows(run, dst.bytes(), &x, &mut out)?;
        } else {
            parallel_rows(run, &q, Kind::F32, &x, src.bytes(), 4 * D, &mut out)?;
        }
        run.record(3, start);
        run.record_total(start);
        check_bits(&out, &expected)?;
        out.fill(f32::NAN);
    }
    Ok(E * n)
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::vec;

    #[test]
    fn upper_words_roundtrip_and_lower_bits_rejected() {
        let mut raw = Vec::new();
        for hi in 0..=u16::MAX {
            raw.extend_from_slice(&((hi as u32) << 16).to_le_bytes());
        }
        let mut packed = vec![0; raw.len() / 2];
        compact(&raw, &mut packed).unwrap();
        assert!(packed
            .chunks_exact(2)
            .zip(raw.chunks_exact(4))
            .all(|(a, b)| a == &b[2..]));
        for i in [0, 1, raw.len() - 3, raw.len() - 4] {
            raw[i] = 1;
            assert!(compact(&raw, &mut packed).is_err());
            raw[i] = 0;
        }
        assert!(compact(&raw[1..], &mut packed).is_err());
        assert!(compact(&raw, &mut packed[1..]).is_err());
    }

    #[test]
    fn catalogue_and_slab_indices() {
        assert_eq!(PACKED * E * 3 * LAYERS, 18_622_709_760);
        assert_eq!(ROUTER * LAYERS, 41_943_040);
        for l in 0..LAYERS {
            for t in routed::matrices(l).unwrap() {
                assert_eq!(t.bytes(t.cols * t.rows).unwrap(), SOURCE);
                assert_eq!(t.rows * stream::stride(t.cols).unwrap(), PACKED);
            }
        }
        let mut slab = Slab::new(GROUP, PACKED).unwrap();
        for (k, m) in slab.bytes_mut().chunks_exact_mut(PACKED).enumerate() {
            m[0] = k as u8;
        }
        let p = Experts(vec![slab]);
        for k in 0..GROUP {
            let m = p.matrix(0, 0, k).unwrap();
            assert_eq!(m[0], k as u8);
            assert_eq!(m.as_ptr().align_offset(64), 0);
        }
        for (l, w, e) in [(0, 0, GROUP), (LAYERS, 0, 0), (0, 3, 0), (0, 0, E)] {
            assert!(p.matrix(l, w, e).is_err());
        }
    }

    #[test]
    fn no_partial_pack_on_short_or_nonrepresentable_input() {
        struct Start(Vec<u8>);
        impl Source for Start {
            fn span(&self, off: usize) -> Option<&[u8]> {
                let start = lookup(0, "ffn_gate_inp.weight")?.start;
                let i = off.checked_sub(start)?;
                self.0.get(i..(i + 4093).min(self.0.len()))
            }
        }
        let mut src = Start(vec![0; 2 * ROUTER]);
        let mut scratch = Vec::new();
        assert_eq!(
            read(
                &src,
                lookup(0, "ffn_gate_inp.weight").unwrap().start,
                2 * ROUTER,
                &mut scratch
            )
            .unwrap(),
            &src.0
        );
        assert!(Routers::new(&src).is_err());
        src.0[1] = 8;
        assert!(matches!(
            Routers::new(&src),
            Err("router is not losslessly representable")
        ));
        assert!(Experts::new(&src).is_err());
        let mut state = Scratch::new(false).unwrap();
        assert!(state.prepare_stream(&src, false).is_err());
        assert_eq!(state.stream_info(), (0, 0));
    }
}

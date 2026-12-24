//! Shared packed KV attention. The USB kernel stores its fixed-size rows in
//! Network. Only the standalone evaluator uses an external variable-size pool.
use super::*;

#[cfg(feature = "kv-fast")]
#[path = "kv_fast.rs"]
mod fast;

#[cfg(all(feature = "kv-fast-bench", target_os = "none"))]
#[path = "kv_fast_bench.rs"]
pub(crate) mod fast_bench;

#[cfg(feature = "kv-probe")]
#[path = "kv_probe.rs"]
pub(crate) mod probe;

#[cfg(all(feature = "kv-format-probe", target_os = "none"))]
#[path = "kv_format.rs"]
pub(crate) mod format;

const fn width(bits: usize) -> usize {
    match bits {
        16 => 2 * HEAD,
        4 | 7 | 8 => 4 + HEAD * bits / 8,
        _ => panic!("bad KV precision"),
    }
}

fn put(dst: &mut [u8], src: &[f32], bits: usize) {
    assert_eq!(src.len(), HEAD);
    assert_eq!(dst.len(), width(bits));
    if bits == 16 {
        for (pair, &x) in dst.chunks_exact_mut(2).zip(src) {
            pair.copy_from_slice(&to_bf(x).to_le_bytes());
        }
        return;
    }
    let mut rounded = [0.; HEAD];
    let mut peak = 0f32;
    for (y, &x) in rounded.iter_mut().zip(src) {
        *y = from_bf(to_bf(x));
        assert!(y.is_finite());
        peak = peak.max(y.abs());
    }
    let limit = (1i32 << (bits - 1)) - 1;
    let scale = if peak == 0. { 1. } else { peak / limit as f32 };
    assert!(scale > 0. && scale.is_finite());
    dst[..4].copy_from_slice(&scale.to_le_bytes());
    // Offset-binary, little-endian bitstream. Unused all-ones code.
    let (mut buf, mut avail, mut at) = (0u32, 0, 4);
    for x in rounded {
        let r = x / scale;
        let q = (r + if r < 0. { -0.5 } else { 0.5 }) as i32;
        buf |= ((q.clamp(-limit, limit) + limit) as u32) << avail;
        avail += bits;
        if avail >= 8 {
            dst[at] = buf as u8;
            at += 1;
            buf >>= 8;
            avail -= 8;
        }
    }
    assert!(avail == 0 && at == dst.len());
}

#[inline]
fn get(src: &[u8], bits: usize, dst: &mut [f32; HEAD]) {
    if bits == 16 {
        for (out, pair) in dst.iter_mut().zip(src.chunks_exact(2)) {
            *out = from_bf(u16::from_le_bytes([pair[0], pair[1]]));
        }
        return;
    }
    // A 7-bit row is 74 bytes, so scales must support unaligned reads.
    let scale = f32::from_le_bytes(src[..4].try_into().unwrap());
    let raw = &src[4..];
    match bits {
        8 => {
            for (out, &q) in dst.iter_mut().zip(raw) {
                *out = (i32::from(q) - 127) as f32 * scale;
            }
        }
        4 => {
            for (out, &q) in dst.chunks_exact_mut(2).zip(raw) {
                out[0] = (i32::from(q & 15) - 7) as f32 * scale;
                out[1] = (i32::from(q >> 4) - 7) as f32 * scale;
            }
        }
        7 => {
            for (out, block) in dst.chunks_exact_mut(8).zip(raw.chunks_exact(7)) {
                out[0] = (i32::from(block[0] & 127) - 63) as f32 * scale;
                for j in 1..7 {
                    let q = (block[j - 1] >> (8 - j)) | (block[j] << j);
                    out[j] = (i32::from(q & 127) - 63) as f32 * scale;
                }
                out[7] = (i32::from(block[6] >> 1) - 63) as f32 * scale;
            }
        }
        _ => unreachable!(),
    }
}

// This is part of USB WORK, below the model at 80 MiB. The evaluator's
// external pool at 304 MiB would overwrite packed projection weights here.
#[cfg(feature = "kv-k8v7")]
#[repr(align(4))]
pub(super) struct DeviceLayer([u8; (width(8) + width(7)) * GROUPS * CTX]);

#[cfg(feature = "kv-k8v7")]
const _: () = {
    assert!(CTX == 2048 && ROPE.len() == CTX * HEAD * 4);
    assert!(core::mem::size_of::<[DeviceLayer; LAYERS]>() <= 60 << 20);
};

#[cfg(feature = "kv-k8v7")]
impl DeviceLayer {
    pub(super) fn attention(
        &mut self,
        used: usize,
        q: &mut [f32],
        k: &mut [f32],
        v: &[f32],
        out: &mut [f32],
    ) {
        #[cfg(feature = "kv-fast")]
        fast::attention(self, used, q, k, v, out);
        #[cfg(not(feature = "kv-fast"))]
        Layer {
            data: Some(&mut self.0),
            k: 8,
            v: 7,
        }
        .attention(used, q, k, v, out);
    }
}

pub(super) struct Layer<'a> {
    // None is the valid all-zero state used by the bare-metal startup.
    data: Option<&'a mut [u8]>,
    k: usize,
    v: usize,
}

impl Layer<'_> {
    #[cfg(any(test, not(feature = "usb")))]
    fn size(&self) -> usize {
        (width(self.k) + width(self.v)) * CTX * GROUPS
    }

    #[inline]
    pub(super) fn attention(
        &mut self,
        used: usize,
        q: &mut [f32],
        k: &mut [f32],
        v: &[f32],
        out: &mut [f32],
    ) {
        #[cfg(feature = "kv-probe")]
        let mut trace = probe::Trace::<1>::default();
        self.compute(
            used,
            q,
            k,
            v,
            out,
            #[cfg(feature = "kv-probe")]
            &mut trace,
        );
        #[cfg(all(feature = "kv-probe", target_os = "none"))]
        crate::accel::kv_time(&trace.us);
    }

    #[inline]
    fn compute(
        &mut self,
        used: usize,
        q: &mut [f32],
        k: &mut [f32],
        v: &[f32],
        out: &mut [f32],
        #[cfg(feature = "kv-probe")] trace: &mut impl probe::Measure,
    ) {
        #[cfg(feature = "kv-probe")]
        trace.begin();
        let n = q.len() / D;
        assert!(n > 0 && n <= BATCH && used + n <= CTX);
        let (kw, vw) = (width(self.k), width(self.v));
        let (keys, values) = self.data.as_mut().unwrap().split_at_mut(kw * GROUPS * CTX);
        for i in 0..n {
            rotate(&mut q[i * D..(i + 1) * D], used + i);
            rotate(&mut k[i * KV..(i + 1) * KV], used + i);
            for g in 0..GROUPS {
                let row = g * CTX + used + i;
                let src = i * KV + g * HEAD;
                put(
                    &mut keys[row * kw..(row + 1) * kw],
                    &k[src..src + HEAD],
                    self.k,
                );
                put(
                    &mut values[row * vw..(row + 1) * vw],
                    &v[src..src + HEAD],
                    self.v,
                );
            }
        }
        // Decode each vector once per batch for both grouped queries.
        // The first legal query for time t is max(0, t-used). The unused
        // triangular part of the scratch scores is never read.
        #[cfg(feature = "kv-probe")]
        trace.mark(probe::APPEND);
        out.fill(0.);
        let mut scratch = [[0f32; CTX]; BATCH * 2];
        let mut vec = [0.; HEAD];
        #[cfg(feature = "kv-probe")]
        trace.mark(probe::ZERO);
        for g in 0..GROUPS {
            crate::service();
            #[cfg(feature = "kv-probe")]
            trace.mark(probe::POLL);
            let base = g * CTX;
            let col = g * HEAD * 2;
            for t in 0..used + n {
                let off = (base + t) * kw;
                #[cfg(feature = "kv-probe")]
                let sample = trace.sample(g, t);
                get(&keys[off..off + kw], self.k, &mut vec);
                #[cfg(feature = "kv-probe")]
                trace.stop(probe::KGET, sample);
                for i in t.saturating_sub(used)..n {
                    let off = i * D + col;
                    let pair = &q[off..off + HEAD * 2];
                    let (mut a, mut b) = (0f32, 0f32);
                    for j in 0..HEAD {
                        a += pair[j] * vec[j];
                        b += pair[HEAD + j] * vec[j];
                    }
                    scratch[2 * i][t] = a * 0.1118034;
                    scratch[2 * i + 1][t] = b * 0.1118034;
                }
            }
            #[cfg(feature = "kv-probe")]
            trace.mark(probe::QK);
            for (h, row) in scratch[..2 * n].iter_mut().enumerate() {
                let live = &mut row[..=used + h / 2];
                let peak = live.iter().copied().fold(f32::NEG_INFINITY, f32::max);
                let mut den = 0f64;
                for z in live.iter_mut() {
                    *z = exp(*z - peak);
                    den += f64::from(*z);
                }
                for z in live {
                    *z /= den as f32;
                }
            }
            #[cfg(feature = "kv-probe")]
            trace.mark(probe::SOFTMAX);
            for t in 0..used + n {
                let off = (base + t) * vw;
                #[cfg(feature = "kv-probe")]
                let sample = trace.sample(g, t);
                get(&values[off..off + vw], self.v, &mut vec);
                #[cfg(feature = "kv-probe")]
                trace.stop(probe::VGET, sample);
                for i in t.saturating_sub(used)..n {
                    let (a, b) = (scratch[2 * i][t], scratch[2 * i + 1][t]);
                    let off = i * D + col;
                    let pair = &mut out[off..off + HEAD * 2];
                    for j in 0..HEAD {
                        pair[j] += a * vec[j];
                        pair[HEAD + j] += b * vec[j];
                    }
                }
            }
            #[cfg(feature = "kv-probe")]
            trace.mark(probe::PV);
        }
    }
}

#[cfg(all(target_os = "none", not(feature = "usb")))]
pub(crate) fn run() -> ! {
    use crate::{sfm, uart, MODEL_CRC, MODEL_LEN};
    use core::{
        mem::{size_of, MaybeUninit},
        ptr::addr_of_mut,
    };
    macro_rules! log { ($($args:tt)*) => {uart::log(format_args!($($args)*))}; }
    struct Work {
        net: Network,
        scores: [f32; BATCH * VOCAB],
    }
    static mut WORK: MaybeUninit<Work> = MaybeUninit::uninit();
    extern "C" {
        static __model_start: [u8; MODEL_LEN];
        static __bss_end: u8;
    }
    // Loader inputs are independent of .bss and stack. Only the validated
    // length is borrowed, leaving guards immediately on both sides.
    const INPUT: usize = 20 << 20;
    const POOL: usize = 304 << 20;
    const HEADER: usize = 16 + 2 * LAYERS;
    let end = core::ptr::addr_of!(__bss_end) as usize;
    let file = unsafe { &__model_start };
    let base = file.as_ptr() as usize;
    assert!(end < INPUT && INPUT + (1 << 20) < base && base + MODEL_LEN < POOL - 4);
    assert_eq!(CTX, 2048);
    let data = unsafe { core::slice::from_raw_parts(INPUT as *const u8, HEADER + 4 * (CTX + 1)) };
    assert_eq!(&data[..4], b"KV01");
    let len = u32at(data, 4) as usize;
    let expected = u32at(data, 8) as usize;
    let tag = u32at(data, 12);
    assert!((1..=CTX).contains(&len));
    let mut seq = [0usize; CTX + 1];
    for (i, id) in seq[..=len].iter_mut().enumerate() {
        *id = u32at(data, HEADER + i * 4) as usize;
        assert!(*id < VOCAB);
    }
    let work = unsafe {
        let p = addr_of_mut!(WORK).cast::<Work>();
        p.write_bytes(0, 1);
        &mut *p
    };
    let s = &mut work.net;
    let mut bytes = 0;
    for (l, layer) in s.cache.iter_mut().enumerate() {
        layer.k = data[16 + l] as usize;
        layer.v = data[16 + LAYERS + l] as usize;
        bytes += layer.size();
    }
    let meta = size_of::<[Layer; LAYERS]>();
    assert!(bytes == expected && POOL + bytes + 4 < 432 << 20);
    let before = (POOL - 4) as *mut u32;
    let after = (POOL + bytes) as *mut u32;
    let mut rest = unsafe {
        before.write_volatile(0x5aa50ff0);
        after.write_volatile(0x0ff05aa5);
        core::slice::from_raw_parts_mut(POOL as *mut u8, bytes)
    };
    for layer in s.cache.iter_mut() {
        let (rows, tail) = rest.split_at_mut(layer.size());
        layer.data = Some(rows);
        rest = tail;
    }
    assert!(rest.is_empty());
    log!("KV01 tag={tag:08x} n={len} ctx={CTX} batch={BATCH} kv={bytes} meta={meta} base={base} end={end} work={}\n",size_of::<Work>());
    if let Err(e) = sfm::validate(file) {
        panic!("{e}");
    }
    log!("CRC {MODEL_CRC:08x}\n");
    for start in (0..len).step_by(BATCH) {
        let to = (start + BATCH).min(len);
        let n = to - start;
        s.advance(file, start, &seq[start..to], false, |l| {
            if start == 0 {
                log!("LAYER {l}\n");
            }
        });
        norm(file, &FRAMES[END], &s.x[..n * D], &mut s.z[..n * D]);
        let logits = &mut work.scores[..n * VOCAB];
        s.proj
            .linear(file, &FRAMES[END + 1..], n, &s.z[..n * D], logits);
        for (i, row) in logits.chunks_exact(VOCAB).enumerate() {
            let pos = start + i + 1;
            let truth = seq[pos];
            let mut best = 0;
            for j in 1..VOCAB {
                if row[j] > row[best] {
                    best = j;
                }
            }
            let peak = row[best];
            let mut den = 0f64;
            for &x in row {
                den += f64::from(exp(x - peak));
            }
            assert!(den.is_finite() && den >= 1.);
            log!(
                "P {pos} {truth} {best} {:08x} {:08x} {:016x}\n",
                peak.to_bits(),
                row[truth].to_bits(),
                den.to_bits()
            );
        }
        assert_eq!(unsafe { before.read_volatile() }, 0x5aa50ff0);
        assert_eq!(unsafe { after.read_volatile() }, 0x0ff05aa5);
    }
    log!("DONE n={len} guards=ok\n");
    loop {
        core::hint::spin_loop()
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    fn layer(k: usize, v: usize) -> Layer<'static> {
        let mut l = Layer { data: None, k, v };
        l.data = Some(vec![0u8; l.size()].leak());
        l
    }

    #[test]
    fn roundtrip_against_independent_scalar() {
        let mut seed = 0x4321abcd_u32;
        for bits in [4, 7, 8, 16] {
            assert_eq!(
                width(bits),
                match bits {
                    4 => 44,
                    7 => 74,
                    8 => 84,
                    _ => 160,
                }
            );
            for run in 0..250 {
                let mut x = [0f32; HEAD];
                for y in &mut x {
                    seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
                    *y = match run {
                        0 => 0.,
                        1 => -1.,
                        2 => 1.,
                        _ => ((seed >> 16) as i16) as f32 / 4096.,
                    };
                }
                let mut bytes = [0xabu8; 164];
                let len = width(bits);
                put(&mut bytes[2..2 + len], &x, bits);
                assert!(bytes[..2]
                    .iter()
                    .chain(&bytes[2 + len..])
                    .all(|&b| b == 0xab));
                let mut got = [0.; HEAD];
                get(&bytes[2..2 + len], bits, &mut got);
                let y = x.map(|x| from_bf(to_bf(x)));
                if bits == 16 {
                    assert_eq!(y, got);
                    continue;
                }
                let peak = y.iter().map(|x| x.abs()).fold(0., f32::max);
                let limit = ((1 << (bits - 1)) - 1) as f32;
                let scale = if peak == 0. { 1. } else { peak / limit };
                for i in 0..HEAD {
                    let q = (y[i] / scale).round().clamp(-limit, limit);
                    assert_eq!(got[i], q * scale);
                    // Read each bit from the wire, independent of get().
                    let mut code = 0;
                    for b in 0..bits {
                        let j = i * bits + b;
                        code |= ((bytes[6 + j / 8] >> (j % 8)) & 1) << b;
                    }
                    assert_eq!(f32::from(code), q + limit);
                }
            }
        }
    }

    fn sample(n: usize, s: usize) -> Vec<f32> {
        (0..n)
            .map(|i| ((i * 113 + s * 211) % 1021) as f32 / 256. - 2.)
            .collect()
    }
    #[test]
    fn check_mask_grouping_and_incremental_append() {
        let n = BATCH + 3;
        for (kb, vb) in [(16, 16), (8, 7), (7, 8), (8, 4), (8, 8)] {
            let mut bulk = layer(kb, vb);
            let mut single = layer(kb, vb);
            let mut scalar = unsafe { Box::<Cache>::new_zeroed().assume_init() };
            let mut q = sample(n * D, 1);
            let mut k = sample(n * KV, 2);
            let v = sample(n * KV, 3);
            let (mut qstep, mut kstep) = (q.clone(), k.clone());
            let (mut qref, mut kref) = (q.clone(), k.clone());
            let mut got = vec![f32::NAN; n * D];
            let mut step = vec![f32::NAN; n * D];
            for t in (0..n).step_by(BATCH) {
                let end = (t + BATCH).min(n);
                let (a, b) = (t * D..end * D, t * KV..end * KV);
                bulk.attention(t, &mut q[a.clone()], &mut k[b.clone()], &v[b], &mut got[a]);
            }
            for t in 0..n {
                let (a, b) = (t * D..(t + 1) * D, t * KV..(t + 1) * KV);
                single.attention(
                    t,
                    &mut qstep[a.clone()],
                    &mut kstep[b.clone()],
                    &v[b.clone()],
                    &mut step[a.clone()],
                );
                if kb == 16 {
                    let mut want = [0.; D];
                    scalar.attend(
                        t,
                        &mut qref[a.clone()],
                        &mut kref[b.clone()],
                        &v[b],
                        &mut want,
                    );
                    assert_eq!(got[a], want);
                }
            }
            assert_eq!(got, step);
            assert_eq!(bulk.data.as_deref(), single.data.as_deref());
            // Start a fresh request after the cache contains later values.
            let mut first = [0.; D];
            bulk.attention(0, &mut [0.; D], &mut [0.; KV], &[-2.; KV], &mut first);
            assert_eq!(first, [-2.; D]);
        }
    }

    #[test]
    fn last_slot_is_live_for_all_formats() {
        for (kb, vb) in [(16, 16), (8, 7), (7, 8), (8, 4), (8, 8)] {
            let mut l = layer(kb, vb);
            let mut out = [0.; D];
            // Unused zero bytes have zero scale, so earlier rows are all zero.
            l.attention(CTX - 1, &mut [0.; D], &mut [0.; KV], &[1.; KV], &mut out);
            assert_eq!(out, [1. / CTX as f32; D]);
        }
    }

    #[cfg(feature = "kv-fast")]
    #[test]
    fn fast_kv_all_codes_and_bf16_peaks() {
        fn sweep<const W: usize>(bits: usize, offset: usize) {
            #[repr(align(4))]
            struct Aligned([u8; 92]);
            let mut tmp = Aligned([0xa5; 92]);
            let storage = &mut tmp.0;
            let bytes: &mut [u8; W] = (&mut storage[offset..offset + W]).try_into().unwrap();
            let limit = (1 << (bits - 1)) - 1;
            let mut expected = [0.; HEAD];
            let mut got = [0.; HEAD];
            // Exhaust the raw code space, including all-ones (which put()
            // never emits). Write each bit independently of either decoder.
            for first in (0..1 << bits).step_by(HEAD) {
                bytes.fill(0);
                for j in 0..HEAD {
                    for k in 0..bits {
                        let bit = j * bits + k;
                        bytes[4 + bit / 8] |= ((((first + j) >> k) & 1) << (bit % 8)) as u8;
                    }
                }
                let peaks = (0u32..0x7f80).map(|p| f32::from_bits(p << 16) / limit as f32);
                for scale in peaks.chain([1., 0.1234567, f32::MIN_POSITIVE, f32::from_bits(1)]) {
                    bytes[..4].copy_from_slice(&scale.to_le_bytes());
                    get(bytes, bits, &mut expected);
                    fast::read::<W>(bytes, &mut got);
                    for j in 0..HEAD {
                        assert_eq!(
                            expected[j].to_bits(),
                            got[j].to_bits(),
                            "bits {bits}, scale {scale:?}, code {}",
                            first + j
                        );
                    }
                }
            }
            assert!(storage[..offset].iter().all(|&x| x == 0xa5));
            assert!(storage[offset + W..].iter().all(|&x| x == 0xa5));
        }
        for offset in 1..=4 {
            sweep::<84>(8, offset);
            sweep::<74>(7, offset);
        }
    }

    #[cfg(feature = "kv-fast")]
    #[test]
    fn fast_kv_every_batch_and_edited_prefix() {
        // DeviceLayer holds bytes only. Avoid a multi-MiB stack allocation.
        let mut dev = unsafe { Box::<DeviceLayer>::new_zeroed().assume_init() };
        let mut reference = layer(8, 7);
        let mut p = 0;
        let mut rng = 0x1bd3_4065u32;
        let mut data = |len| -> Vec<f32> {
            (0..len)
                .map(|_| {
                    rng = rng.wrapping_mul(1664525).wrapping_add(1013904223);
                    ((rng >> 16) as i32 - 32768) as f32 / 4096.
                })
                .collect()
        };
        for n in (1..=BATCH).chain([1, 4, 13, BATCH, 1]) {
            if p >= 136 {
                p = 11;
            }
            let mut q = data(n * D);
            let mut k = data(n * KV);
            let v = data(n * KV);
            let mut got = vec![f32::NAN; n * D];
            let mut want = got.clone();
            reference.attention(p, &mut q.clone(), &mut k.clone(), &v, &mut want);
            dev.attention(p, &mut q, &mut k, &v, &mut got);
            for (j, (a, b)) in got.iter().zip(&want).enumerate() {
                assert_eq!(
                    a.to_bits(),
                    b.to_bits(),
                    "position {p}, batch {n}, element {j}"
                );
            }
            assert_eq!(dev.0.as_slice(), reference.data.as_deref().unwrap());
            p += n;
        }
    }

    #[cfg(feature = "kv-k8v7")]
    #[test]
    fn device_rows_match_evaluator_at_context_end_and_after_restart() {
        assert_eq!(core::mem::size_of::<[DeviceLayer; LAYERS]>(), 62_128_128);
        let mut dev = unsafe { Box::<DeviceLayer>::new_zeroed().assume_init() };
        let mut reference = layer(8, 7);
        for (pos, n) in [(CTX - BATCH - 1, BATCH), (CTX - 1, 1), (0, 3), (1, 1)] {
            let mut q = sample(n * D, 42);
            let mut k = sample(n * KV, 17);
            let v = sample(n * KV, 65);
            let mut got = vec![f32::NAN; n * D];
            let mut want = got.clone();
            reference.attention(pos, &mut q.clone(), &mut k.clone(), &v, &mut want);
            dev.attention(pos, &mut q, &mut k, &v, &mut got);
            assert_eq!(got, want);
            assert_eq!(dev.0.as_slice(), reference.data.as_deref().unwrap());
        }
    }

    // Compare arithmetic independently of emulation, using the actual
    // model index, IDs and QEMU's raw output. No oracle inside the guest.
    #[test]
    #[cfg(not(feature = "usb"))]
    #[ignore = "requires the SFM2 model and a completed QEMU log"]
    fn exact_guest_log() {
        let prefix = std::env::var("KV_LOG").unwrap();
        let model = std::fs::read(std::env::var("KV_MODEL").unwrap()).unwrap();
        crate::sfm::validate(&model).unwrap();
        let req = std::fs::read(format!("{prefix}.bin")).unwrap();
        let log = std::fs::read_to_string(format!("{prefix}.log")).unwrap();
        let n = u32at(&req, 4) as usize;
        assert_eq!(req.len(), 64 + 4 * (n + 1));
        let ids: Vec<usize> = (0..=n).map(|i| u32at(&req, 64 + 4 * i) as usize).collect();
        let mut net = unsafe { Box::<Network>::new_zeroed().assume_init() };
        for l in 0..LAYERS {
            net.cache[l] = layer(req[16 + l] as usize, req[16 + LAYERS + l] as usize);
        }
        let mut outputs = log.lines().filter(|line| line.starts_with("P "));
        for start in (0..n).step_by(BATCH) {
            let end = (start + BATCH).min(n);
            let count = end - start;
            net.advance(&model, start, &ids[start..end], false, |_| {});
            norm(
                &model,
                &FRAMES[END],
                &net.x[..count * D],
                &mut net.z[..count * D],
            );
            let mut y = vec![0.; count * VOCAB];
            let net = &mut *net;
            net.proj.linear(
                &model,
                &FRAMES[END + 1..],
                count,
                &net.z[..count * D],
                &mut y,
            );
            for (i, row) in y.chunks_exact(VOCAB).enumerate() {
                let pos = start + i + 1;
                let truth = ids[pos];
                let best = (1..VOCAB).fold(0, |b, j| if row[j] > row[b] { j } else { b });
                let den: f64 = row.iter().map(|&x| f64::from(exp(x - row[best]))).sum();
                let line = format!(
                    "P {pos} {truth} {best} {:08x} {:08x} {:016x}",
                    row[best].to_bits(),
                    row[truth].to_bits(),
                    den.to_bits()
                );
                assert_eq!(outputs.next(), Some(line.as_str()));
            }
        }
        assert!(outputs.next().is_none());
        assert!(log
            .lines()
            .any(|line| line == format!("DONE n={n} guards=ok")));
    }
}

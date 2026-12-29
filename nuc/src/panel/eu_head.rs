//! Full vocabulary fixture for the one-shot native GPU comparison.
//! All CPU reference and diagnostic storage stays outside the DMA image.
use super::*;
use alloc::vec;
#[cfg(test)]
pub(crate) mod tests;

pub(crate) const ROWS: usize = 151936;
pub(crate) const COLS: usize = 2048;
pub(crate) const PACKED: usize = ROWS * 1280;
pub(crate) const INPUT_BYTES: usize = if cfg!(feature = "native-share") {
    131072
} else {
    65536
};
pub(crate) const POSITIONS: usize = 4;
const _: () = assert!(PACKED + POSITIONS * COLS * 4 == crate::igpu::HEAD_BYTES);

pub(crate) struct Prepared {
    pub packed: Vec<u8>,
    pub inputs: Vec<u8>,
    pub reference: Vec<f32>,
    pub single: [u64; POSITIONS],
    pub parallel: [u64; POSITIONS],
    #[cfg(all(feature = "native-reuse", target_os = "uefi"))]
    pub batch: [[u64; POSITIONS]; 4],
    pub active: [usize; 4],
    pub restored: usize,
}

fn activation(group: &Input, byte: bool, dst: &mut [u8]) {
    let mut fields = [0u32; 24];
    if byte {
        // The panel stores octet columns 0,4,1,5 in the low nibbles of
        // one dword and 2,6,3,7 in the high nibbles. Keep every x bit.
        for i in 0..8 {
            let base = (i / 2) * 8 + (i % 2) * 2;
            for (j, d) in [0, 4, 1, 5].into_iter().enumerate() {
                let c = base + d;
                let x = (group.pairs[c / 2] >> (16 * (c % 2))) as u16;
                fields[i] |= u32::from(x & 255) << (8 * j);
                fields[8 + i] |= u32::from(x >> 8) << (8 * j);
            }
        }
    } else {
        fields[..16].copy_from_slice(&group.pairs.map(|p| p as u32));
    }
    fields[16] = group.factor.to_bits();
    fields[17] = (-group.correction) as u32;
    for (start, value) in dst.chunks_exact_mut(4).zip(fields) {
        start.copy_from_slice(&value.to_le_bytes());
    }
}

// Place the four byte-plane inputs in low slots. In speed mode the high
// slots mirror them. For multi-column kernels the high half is interleaved
// by group so all inputs are read with at most three block messages.
#[cfg(feature = "native-speed")]
pub(crate) fn mirror_inputs(x: &mut [u8]) {
    assert_eq!(x.len(), INPUT_BYTES);
    for i in 0..4 {
        let a = (2 * i + 1) * 8192;
        x.copy_within(a..a + 8192, i * 8192);
    }
    #[cfg(not(feature = "native-reuse"))]
    x.copy_within(..4 * 8192, 4 * 8192);
    #[cfg(feature = "native-reuse")]
    {
        x[32768..].fill(0);
        for g in 0..64 {
            for j in 0..4 {
                let a = j * 8192 + g * 96;
                x.copy_within(a..a + 96, 32768 + (4 * g + j) * 96);
                #[cfg(feature = "native-share")]
                {
                    // Alternate read-only views, made once before any launch.
                    // Retain the two byte planes and both metadata dwords.
                    x.copy_within(a..a + 72, 65536 + j * 8192 + g * 128);
                    let dense = 98304 + g * 512;
                    x.copy_within(a..a + 64, dense + j * 64);
                    x.copy_within(a + 64..a + 72, dense + 256 + j * 8);
                }
            }
        }
    }
}

// The S4P4T shader reads exactly this interleaved view. Use the same
// i16 rounding, group scale and correction as the Zswap CPU projection.
#[cfg(feature = "native-generate")]
pub(crate) fn dense(groups: &[Input], x: &mut [u8]) -> Result<(), &'static str> {
    if groups.len() != POSITIONS * COLS / 32 || x.len() != INPUT_BYTES {
        return Err("four-input");
    }
    let mut plane = [0u8; 72];
    for (j, position) in groups.chunks_exact(COLS / 32).enumerate() {
        for (g, group) in position.iter().enumerate() {
            if !group.factor.is_finite() {
                return Err("four-factor");
            }
            activation(group, true, &mut plane);
            let base = DENSE + g * 512;
            let data = base + j * 64;
            let meta = base + 256 + j * 8;
            x[data..data + 64].copy_from_slice(&plane[..64]);
            x[meta..meta + 8].copy_from_slice(&plane[64..]);
        }
    }
    Ok(())
}
#[cfg(feature = "native-generate")]
pub(crate) const DENSE: usize = 98304;

// Lay out 8 hardware threads' 128 + 128 + 64 byte messages side by side.
// Emit just one DMA chunk at a time. 2 MiB boundaries can bisect a group.
#[cfg(feature = "native-stripe")]
pub(crate) fn stripe_chunk(packed: &[u8], offset: usize, dst: &mut [u8]) {
    assert_eq!(packed.len() % (8 * 20480), 0);
    assert!(offset % 64 == 0 && dst.len() % 64 == 0);
    assert!(offset <= packed.len() && dst.len() <= packed.len() - offset);
    for (i, line) in dst.chunks_exact_mut(64).enumerate() {
        let index = offset / 64 + i;
        let group = index / 40;
        let word = index % 40;
        let (lane, part) = if word < 32 {
            ((word % 16) / 2, (word / 16) * 2 + word % 2)
        } else {
            (word - 32, 4)
        };
        let panel = (group / 64) * 8 + lane;
        let src = panel * 20480 + (group % 64) * 320 + part * 64;
        line.copy_from_slice(&packed[src..src + 64]);
    }
}

fn cpu(packed: &[u8], input: &[Input], out: &mut [f32]) {
    for (p, dst) in packed.chunks_exact(20480).zip(out.chunks_exact_mut(16)) {
        for (k, four) in dst.chunks_exact_mut(4).enumerate() {
            #[cfg(target_arch = "x86_64")]
            let [v] = product::<1, false, 16>(p, 320, input, 64, &[], 4 * k);
            #[cfg(not(target_arch = "x86_64"))]
            let [v] = scalar::<1>(p, 320, input, 64, 16, 4 * k);
            four.copy_from_slice(&v);
        }
    }
}

pub(crate) fn top(scores: &[f32]) -> (usize, usize, u32, u32) {
    let (mut a, mut b) = (0, 1);
    if scores[b] > scores[a] {
        core::mem::swap(&mut a, &mut b);
    }
    for i in 2..scores.len() {
        if scores[i] > scores[a] {
            b = a;
            a = i;
        } else if scores[i] > scores[b] {
            b = i;
        }
    }
    (a, b, scores[a].to_bits(), scores[b].to_bits())
}

// Independent top two from the original CPU decode trace, before EU runs.
const TOP: [(usize, usize, u32, u32); POSITIONS] = [
    (2374, 3241, 0x41e4eb15, 0x41932424),
    (62, 47207, 0x41c4c70c, 0x419025b2),
    (982, 25, 0x41babcf5, 0x41890b7d),
    (750, 1499, 0x41a93c2e, 0x419baad6),
];

pub(crate) fn prepare(raw: &[u8], clock: impl Fn() -> u64) -> Result<Prepared, &'static str> {
    if raw.len() != crate::igpu::HEAD_BYTES || crate::model::crc32(0, raw) != 0x1414_f2c0 {
        return Err("head-integrity");
    }
    let (weights, hidden) = raw.split_at(PACKED);
    let decode = |s: &[u8]| f32::from_le_bytes(s.try_into().unwrap());
    if weights[ROWS * 1024..]
        .chunks_exact(4)
        .chain(hidden.chunks_exact(4))
        .map(decode)
        .any(|v| !v.is_finite() || v.abs() > 65536.)
    {
        return Err("head-range");
    }
    let mut p = Prepared {
        packed: Vec::new(),
        inputs: vec![0; INPUT_BYTES],
        reference: vec![0.; POSITIONS * ROWS],
        single: [0; POSITIONS],
        parallel: [0; POSITIONS],
        #[cfg(all(feature = "native-reuse", target_os = "uefi"))]
        batch: [[0; POSITIONS]; 4],
        active: [0; 4],
        restored: 0,
    };
    p.packed.try_reserve_exact(PACKED).map_err(|_| "head-ram")?;
    p.packed.resize(PACKED, 0);
    pack_rows::<16>(Format::QW41Coder3, weights, ROWS, COLS, &mut p.packed);
    let x: Vec<_> = hidden.chunks_exact(4).map(decode).collect();
    let mut groups = Vec::with_capacity(64);
    for (i, (src, dst)) in x
        .chunks_exact(COLS)
        .zip(p.reference.chunks_exact_mut(ROWS))
        .enumerate()
    {
        let begin = clock();
        groups.clear();
        groups.extend(src.chunks_exact(32).map(Input::new));
        cpu(&p.packed, &groups, dst);
        p.single[i] = clock().wrapping_sub(begin);
        if dst.iter().any(|v| !v.is_finite()) || top(dst) != TOP[i] {
            return Err("head-cpu");
        }
        for (g, group) in groups.iter().enumerate() {
            for plane in 0..2 {
                let start = (2 * i + plane) * 8192 + 96 * g;
                activation(group, plane == 1, &mut p.inputs[start..start + 96]);
            }
        }
    }
    #[cfg(target_os = "uefi")]
    {
        // The exact AVX-512/VNNI pool used in 3B generation. Join all APs
        // and restore the BSP state before any mapping or GPU submission.
        if !vnni_supported() {
            return Err("head-vnni");
        }
        let kernel = Kernel::PiBlockGuidePool4;
        let mut workers = Workers::new(kernel).ok_or("head-pool")?;
        workers.trial = Some(Trial::new(Port::Zswap, false));
        let mut got = vec![0f32; ROWS];
        for (i, (src, reference)) in x
            .chunks_exact(COLS)
            .zip(p.reference.chunks_exact(ROWS))
            .enumerate()
        {
            got.fill(f32::NAN);
            let begin = clock();
            apply(
                Format::QW41Coder3,
                &p.packed,
                ROWS,
                COLS,
                src,
                &mut got,
                Some(&workers),
                kernel,
                None,
            );
            p.parallel[i] = clock().wrapping_sub(begin);
            if workers.failures.get() != 0
                || got
                    .iter()
                    .zip(reference)
                    .any(|(a, b)| a.to_bits() != b.to_bits())
            {
                return Err("head-pool-mismatch");
            }
        }
        #[cfg(feature = "native-reuse")]
        {
            // Count a row once per call, even when it produces multiple scores.
            got.resize(ROWS * POSITIONS, f32::NAN);
            for (round, timings) in p.batch.iter_mut().enumerate() {
                for i in 0..POSITIONS {
                    let n = if round % 2 == 0 { i + 1 } else { POSITIONS - i };
                    let result = &mut got[..ROWS * n];
                    result.fill(f32::NAN);
                    let begin = clock();
                    apply(
                        Format::QW41Coder3,
                        &p.packed,
                        ROWS,
                        COLS,
                        &x[..COLS * n],
                        result,
                        Some(&workers),
                        kernel,
                        None,
                    );
                    timings[n - 1] = clock().wrapping_sub(begin);
                    if workers.failures.get() != 0
                        || result
                            .iter()
                            .zip(&p.reference[..ROWS * n])
                            .any(|(a, b)| a.to_bits() != b.to_bits())
                    {
                        return Err("head-batch-mismatch");
                    }
                }
            }
        }
        let stats = workers.pool_stats();
        let v = workers.vector_stats();
        if stats.width != 4
            || stats.rows.contains(&0)
            || stats.overlap == 0
            || v.entered == 0
            || v.entered != v.restored
            || v.skipped != 0
        {
            return Err("head-pool-state");
        }
        p.active = stats.rows;
        p.restored = v.restored;
    }
    Ok(p)
}

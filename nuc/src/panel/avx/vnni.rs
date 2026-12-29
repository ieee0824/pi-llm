//! Exact EVEX kernels. Only entered after CPUID and the CPU-local XCR0 check.
//! Each row accumulates groups in order. All reordering is in the integer dot.
use super::{Input, Job, Port};
use core::{
    mem::{offset_of, size_of},
    sync::atomic::Ordering,
};

const MASKS: [u32; 18] = [
    0x000f000f, 0x00f000f0, 0x0f000f00, 0x0f0f0f0f,
    // Little-endian indices 1, 0, 3, 2, ... for a VPSHUFB lane.
    0x02030001, 0x06070405, 0x0a0b0809, 0x0e0f0c0d,
    // VBMI low-byte start indices within each 64-bit lane. High bytes
    // are masked away. Word i starts 16*i bits into the lane.
    0x00140004, 0x00340024, 0x00180008, 0x00380028, 0x001c000c, 0x003c002c,
    // Exchange the two input words within each dword for the pair LUT.
    0x01000302, 0x05040706, 0x09080b0a, 0x0d0c0f0e,
];
const _: () = {
    assert!(size_of::<Input>() == 72);
    assert!(offset_of!(Input, pairs) == 0);
    assert!(offset_of!(Input, correction) == 64);
    assert!(offset_of!(Input, factor) == 68);
};

pub(super) fn features(ebx: u32, ecx: u32) -> bool {
    // CPUID.(EAX=7, ECX=0): AVX512F, AVX512BW, AVX512VL, AVX512_VNNI.
    const NEEDED: u32 = (1 << 16) | (1 << 30) | (1 << 31);
    ebx & NEEDED == NEEDED && ecx & (1 << 11) != 0
}

include!(concat!(env!("OUT_DIR"), "/vnni.rs"));
type Dot = unsafe fn(*const u8, *const Input, usize, *mut f32);

pub(super) unsafe fn single_panel(src: *const u8, inputs: *const Input, n: usize, dst: *mut f32) {
    unsafe { zswappf1(src, inputs, n, dst) }
}

fn table(port: Port) -> [Dot; 3] {
    match port {
        Port::Yword => [yword1, yword2, yword4],
        Port::Ybyte => [ybyte1, ybyte2, ybyte4],
        Port::Zword => [zword1, zword2, zword4],
        Port::Zbyte => [zbyte1, zbyte2, zbyte4],
        Port::ZwordPf | Port::Zword3 => [zwordpf1, zwordpf2, zwordpf4],
        Port::ZbytePf => [zbytepf1, zbytepf2, zbytepf4],
        Port::Zswap | Port::Zlocal => [zswappf1, zswappf2, zswappf4],
        _ if port.vbmi() => [zswappf1, zvbmipf2, zvbmipf4],
        _ => unreachable!(),
    }
}

// Diagnostic only. Recompute the original pairs in four-lane groups,
// including when the main kernel uses low/high byte planes.
#[inline(never)]
fn verify<const R: usize>(panel: &[u8], input: &[Input], result: &[f32; R]) -> usize {
    let mut bad = 0;
    for base in (0..R).step_by(4) {
        let [expected] =
            super::super::product::<1, false, R>(panel, 20 * R, input, input.len(), &[], base);
        for (i, v) in expected.iter().enumerate() {
            bad += (v.to_bits() != result[base + i].to_bits()) as usize;
        }
    }
    bad
}

// SAFETY: callers validated AVX512F/BW/VL/VNNI and XSAVE components
// 1,2,5,6,7 on *this* CPU, and keep them enabled throughout the call.
// The two VBMI paths additionally require CPUID.7.0:ECX[1].
#[target_feature(enable = "avx2")]
pub(super) unsafe fn rows<const R: usize>(
    job: &Job<'_>,
    port: Port,
    mut first: Option<usize>,
    limit: usize,
) -> usize {
    assert!(R == if port.zmm() { 16 } else { 8 });
    assert!(job.block && job.size == 80 && job.rows % R == 0 && job.groups > 0);
    let dots = table(port);
    let shadow = job.trial.filter(|t| t.shadow);
    let mut mismatches = 0;
    let input = if port.byte_dot() {
        job.split
    } else {
        job.inputs
    };
    let groups = job.groups;
    let n = job.inputs.len() / groups;
    assert_eq!(input.len(), n * groups);
    let width = 20 * R * groups;
    let use_lut = port == Port::Ztable && n == 2 && groups == 64;
    if use_lut {
        assert_eq!(job.leading.len(), groups);
    }
    let fine = port == Port::Zgrain && groups == 344 && job.second.is_none() && n <= 4;
    let batch_finish = fine || (port == Port::Znext && job.trial.is_some_and(|t| t.batch_finish));
    let ahead = port == Port::Znext && n <= 2 && groups >= 3;
    let mut written = 0;
    while written < limit {
        let chunk = match first.take() {
            Some(row) => job.chunk_at(row),
            // The first 64 rows per lane were reserved at publication.
            // A single (unpaired) matrix has no internal padding.
            None if fine => {
                let at = job.next.fetch_add(16, Ordering::Relaxed);
                (at < job.rows).then(|| (job.first, at, at + 16))
            }
            None => job.chunk(),
        };
        let Some((m, start, end)) = chunk else { break };
        for row in (start..end).step_by(R) {
            let offset = (row / R) * width;
            let follow = ahead && row + R < end;
            let span = if follow { width * 2 } else { width };
            let owned = &m.bytes[offset..offset + span];
            let panel = &owned[..width];
            let mut pos = 0;
            while pos < n {
                let (dot, count): (Dot, usize) = match n - pos {
                    1 => (dots[0], 1),
                    3 if port == Port::Zword3 => (zwordpf3, 3),
                    3 if port.vbmi() => (zvbmipf3, 3),
                    3 if port.triples() => (zswappf3, 3),
                    2 | 3 => (dots[1], 2),
                    _ => (dots[2], 4),
                };
                let x = &input[pos * groups..(pos + count) * groups];
                let mut result = [[0f32; R]; 4];
                // SAFETY: the generated entry reads groups complete R-row
                // panels, count contiguous sequences of groups Inputs, and
                // writes exactly R*count unaligned floats. No EFI calls.
                let dest = result.as_mut_ptr().cast();
                unsafe {
                    if use_lut {
                        // One 256-byte table per group, built for these
                        // exact two positions, immutable until pool.join().
                        zleadingpf2(
                            panel.as_ptr(),
                            x.as_ptr(),
                            groups,
                            dest,
                            job.leading.as_ptr().cast(),
                        );
                    } else if follow {
                        // This variant prefetches up to the third group of
                        // the next panel, contained in the owned slice.
                        let next: Dot = if n == 1 { znextpf1 } else { znextpf2 };
                        next(owned.as_ptr(), x.as_ptr(), groups, dest)
                    } else {
                        dot(panel.as_ptr(), x.as_ptr(), groups, dest)
                    }
                };
                for (i, values) in result[..count].iter().enumerate() {
                    if shadow.is_some() {
                        let start = (pos + i) * groups;
                        mismatches += verify(panel, &job.inputs[start..start + groups], values);
                    }
                    let at = (pos + i) * job.rows + row;
                    for (d, v) in m.output[at..at + R].iter().zip(values) {
                        d.store(v.to_bits(), Ordering::Relaxed);
                    }
                }
                pos += count;
            }
        }
        if !batch_finish {
            job.finished.fetch_add(end - start, Ordering::Release);
        }
        written += end - start;
    }
    if batch_finish && written != 0 {
        // No observer consumes any output until all lanes have joined.
        job.finished.fetch_add(written, Ordering::Release);
    }
    if let Some(t) = shadow {
        t.checked.fetch_add(written * n, Ordering::Relaxed);
        t.mismatches.fetch_add(mismatches, Ordering::Relaxed);
    }
    written
}

#[test]
fn swap_all_words_and_signed_extremes() {
    let indices = MASKS[4..8].iter().flat_map(|x| x.to_le_bytes());
    assert!(indices.eq((0..16).map(|i| i ^ 1)));
    assert!(MASKS[14..18]
        .iter()
        .flat_map(|x| x.to_le_bytes())
        .eq((0..16).map(|i| i ^ 2)));
    for code in 0..=u16::MAX {
        let swap = code.swap_bytes();
        let lo = MASKS[0] as u16;
        let hi = MASKS[1] as u16;
        let q = [code & lo, code & hi, swap & lo, swap & hi].map(i32::from);
        for x in [[-32768, 32767, 32767, -32768], [32767; 4], [-32768; 4]] {
            let low_sum = 8 * (x[0] * q[0] + x[2] * q[2]);
            let high_sum = 8 * (x[1] * q[1] + x[3] * q[3]);
            let expected: i64 = (0..4)
                .map(|j| 8 * i64::from(x[j]) * i64::from((code >> (4 * j)) & 15))
                .sum();
            assert_eq!(high_sum & 15, 0);
            assert_eq!(i64::from(low_sum + (high_sum >> 4)), expected);
        }
    }
}

#[test]
fn every_vnni_cpuid_flag_is_required() {
    let ebx = 0xc0010000;
    assert!(features(ebx, 0x800));
    for bit in [16, 30, 31] {
        assert!(!features(ebx ^ (1 << bit), u32::MAX));
    }
    assert!(!features(u32::MAX, !0x800));
}

#[test]
fn vbmi_all_words_with_neighbor_bits() {
    let masks = &MASKS[8..14];
    let controls: [u64; 3] =
        core::array::from_fn(|k| (masks[2 * k] as u64) | ((masks[2 * k + 1] as u64) << 32));
    for word in 0..4 {
        let base = word * 16;
        for fill in [0, u64::MAX] {
            let surrounding = fill & !(65535u64 << base);
            for code in 0..=u16::MAX {
                let lane = surrounding | ((code as u64) << base);
                for (i, ctrl) in controls.iter().enumerate() {
                    let bit = ((ctrl >> base) & 63) as u32;
                    assert_eq!(
                        lane.rotate_right(bit) & 15,
                        (code as u64 >> (4 * (i + 1))) & 15
                    );
                }
            }
        }
    }
}

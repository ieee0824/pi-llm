//! Exact EVEX kernels. Only entered after CPUID and the CPU-local XCR0 check.
//! Each row accumulates groups in order. All reordering is in the integer dot.
use super::{Input, Job, Port};
use core::{
    mem::{offset_of, size_of},
    sync::atomic::Ordering,
};

const MASKS: [u32; 8] = [
    0x000f000f, 0x00f000f0, 0x0f000f00, 0x0f0f0f0f,
    // Little-endian indices 1, 0, 3, 2, ... for a VPSHUFB lane.
    0x02030001, 0x06070405, 0x0a0b0809, 0x0e0f0c0d,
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

fn table(port: Port) -> [Dot; 3] {
    match port {
        Port::Yword => [yword1, yword2, yword4],
        Port::Ybyte => [ybyte1, ybyte2, ybyte4],
        Port::Zword => [zword1, zword2, zword4],
        Port::Zbyte => [zbyte1, zbyte2, zbyte4],
        Port::ZwordPf | Port::Zword3 => [zwordpf1, zwordpf2, zwordpf4],
        Port::ZbytePf => [zbytepf1, zbytepf2, zbytepf4],
        Port::Zswap => [zswappf1, zswappf2, zswappf4],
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
    let mut written = 0;
    while written < limit {
        let chunk = match first.take() {
            Some(row) => job.chunk_at(row),
            None => job.chunk(),
        };
        let Some((m, start, end)) = chunk else { break };
        for row in (start..end).step_by(R) {
            let offset = (row / R) * width;
            let panel = &m.bytes[offset..offset + width];
            let mut pos = 0;
            while pos < n {
                let (dot, count): (Dot, usize) = match n - pos {
                    1 => (dots[0], 1),
                    3 if port == Port::Zword3 => (zwordpf3, 3),
                    3 if port == Port::Zswap => (zswappf3, 3),
                    2 | 3 => (dots[1], 2),
                    _ => (dots[2], 4),
                };
                let x = &input[pos * groups..(pos + count) * groups];
                let mut result = [[0f32; R]; 4];
                // SAFETY: the generated entry reads groups complete R-row
                // panels, count contiguous sequences of groups Inputs, and
                // writes exactly R*count unaligned floats. No EFI calls.
                unsafe {
                    dot(
                        panel.as_ptr(),
                        x.as_ptr(),
                        groups,
                        result.as_mut_ptr().cast(),
                    )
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
        job.finished.fetch_add(end - start, Ordering::Release);
        written += end - start;
    }
    if let Some(t) = shadow {
        t.checked.fetch_add(written * n, Ordering::Relaxed);
        t.mismatches.fetch_add(mismatches, Ordering::Relaxed);
    }
    written
}

#[test]
fn swap_all_words_and_signed_extremes() {
    let indices = MASKS[4..].iter().flat_map(|x| x.to_le_bytes());
    assert!(indices.eq((0..16).map(|i| i ^ 1)));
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

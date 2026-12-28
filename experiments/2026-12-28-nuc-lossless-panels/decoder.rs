//! Synthetic probe injected only in a disposable Bochs guest.
use core::arch::{asm, x86_64::__cpuid_count};

#[repr(align(64))]
struct Align([u8; 512]);

// Caller checks VBMI in the current vCPU and holds the wide register guard.
// The 56-byte packed block always has 8 accessible bytes following it.
#[target_feature(enable = "avx512f,avx512bw,avx512vbmi")]
unsafe fn decode<const PAIR: bool>(
    src: &[u8; 64],
    idx: &[u8; 64],
    lut: &[u8; 128],
    dst: &mut [u32; 16],
) {
    let m1 = if PAIR { 0x0808080808080808u64 } else { 0xaaaa };
    let m2 = if PAIR {
        0x8080808080808080u64
    } else {
        0x8888888888888888
    };
    unsafe {
        asm!(
            "kmovq k1, {m1}",
            "kmovq k2, {m2}",
            "vmovdqu64 zmm12, [{idx}]",
            "vmovdqu64 zmm13, [{lut}]",
            "vmovdqu64 zmm14, [{lut}+64]",
            "vpermb zmm27, zmm12, zmmword ptr [{src}]",
            ".if {pair}",
            "vpermb zmm27 {{k1}}, zmm27, zmm13",
            "vpermb zmm27 {{k2}}, zmm27, zmm14",
            ".else",
            "vpsrld zmm27 {{k1}}, zmm27, 4",
            "vpermb zmm27 {{k2}}, zmm27, zmm13",
            ".endif",
            "vmovdqu64 [{dst}], zmm27",
            pair=const PAIR as usize,
            m1=in(reg) m1,m2=in(reg) m2,
            idx=in(reg) idx.as_ptr(),lut=in(reg) lut.as_ptr(),
            src=in(reg) src.as_ptr(),dst=in(reg) dst.as_mut_ptr(),
            out("k1") _,out("k2") _,out("zmm12") _,out("zmm13") _,
            out("zmm14") _,out("zmm27") _,
            options(nostack,preserves_flags),
        )
    }
}

pub fn verify() -> usize {
    assert_ne!(__cpuid_count(7, 0).ecx & 2, 0);
    let mut total = 0;
    let mut state = 0xbadda055_u32;
    for pair in [false, true] {
        let order = if pair {
            [0, 1, 2, 3, 4, 5, 6, 3]
        } else {
            [0, 1, 2, 3, 3, 4, 5, 6]
        };
        let idx = core::array::from_fn(|j| (j / 8 * 7 + order[j % 8]) as u8);
        let lut = core::array::from_fn(|i| {
            let n = if pair { i } else { i & 15 };
            (n as u8).wrapping_mul(53).wrapping_add(179)
        });
        let mut blocks = Align([0x9b; 512]);
        for round in 0..8 {
            for g in 0..8 {
                let mut reference = [0u32; 16];
                for j in 0..8 {
                    let p = &mut blocks.0[g * 56 + j * 7..][..7];
                    state = state.wrapping_mul(1664525).wrapping_add(1013904223);
                    let low = state & 0xffffff;
                    state = state.wrapping_mul(1664525).wrapping_add(1013904223);
                    let high = state & 0xffffff;
                    let even = (8 * g + j + round) % if pair { 64 } else { 16 };
                    let odd = if pair {
                        64 + even
                    } else {
                        (j + 3 * round + g) % 16
                    };
                    let field = if pair {
                        u64::from(low) | ((even as u64) << 24) | (u64::from(high) << 32)
                    } else {
                        u64::from(low)
                            | ((even as u64) << 24)
                            | (u64::from(high) << 28)
                            | ((odd as u64) << 52)
                    };
                    p.copy_from_slice(&field.to_le_bytes()[..7]);
                    reference[2 * j] = low | (u32::from(lut[even]) << 24);
                    reference[2 * j + 1] = high | (u32::from(lut[odd]) << 24);
                }
                let input = (&blocks.0[56 * g..][..64]).try_into().unwrap();
                let mut output = [0u32; 16];
                let ok = crate::panel::with_wide_state(|| unsafe {
                    if pair {
                        decode::<true>(input, &idx, &lut, &mut output)
                    } else {
                        decode::<false>(input, &idx, &lut, &mut output)
                    }
                });
                assert!(ok);
                assert_eq!(reference, output);
                total += output.len();
            }
        }
    }
    total
}

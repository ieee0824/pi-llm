//! Convert a bounded slice of 32-float groups to the existing panel input.
//! Only integer reductions change order. Keep both scalar divisions and
//! the two rounding points before truncation in Input::simultaneous.
use super::Input;
use core::{arch::x86_64::*, mem::MaybeUninit};

/// # Safety
/// The caller enables AVX-512F/BW on this CPU, guards the vector state for
/// the entire call and provides one output slot for each 32 input floats.
#[target_feature(enable = "avx512f,avx512bw")]
#[inline(never)]
pub(super) unsafe fn convert(src: &[f32], dst: &mut [MaybeUninit<Input>]) -> [usize; 2] {
    let mut skipped = [0; 2];
    let (groups, tail) = src.as_chunks::<32>();
    assert!(tail.is_empty() && groups.len() == dst.len());
    let sign = _mm512_set1_epi32(i32::MIN);
    let half = _mm512_set1_epi32(0.5f32.to_bits() as i32);
    let order = _mm512_setr_epi64(0, 2, 4, 6, 1, 3, 5, 7);
    const MIN: u32 = f32::MIN_POSITIVE.to_bits();
    for (x, slot) in groups.iter().zip(dst) {
        // SAFETY: x contains two complete, possibly unaligned ZMM loads.
        let (a, b) = unsafe {
            (
                _mm512_loadu_ps(x.as_ptr()),
                _mm512_loadu_ps(x.as_ptr().add(16)),
            )
        };

        // Absolute normal floats sort in bit order. Bias their encoding so
        // zero/subnormal inputs wrap above all normals, as do NaNs and Inf.
        // One unsigned reduction thus screens both halves for special cases.
        let key = |v| {
            let mag = _mm512_andnot_si512(sign, _mm512_castps_si512(v));
            _mm512_sub_epi32(mag, _mm512_set1_epi32(MIN as i32))
        };
        let high = _mm512_reduce_max_epu32(_mm512_max_epu32(key(a), key(b)));
        if high > f32::MAX.to_bits() - MIN {
            skipped[0] += 1;
            slot.write(Input::simultaneous(x));
            continue;
        }
        let peak = f32::from_bits(high + MIN);
        let inv = 32767.0 / peak;
        if !inv.is_finite() {
            skipped[1] += 1;
            slot.write(Input::simultaneous(x));
            continue;
        }
        let scale = _mm512_set1_ps(inv);
        let quant = |v| {
            let y = _mm512_mul_ps(v, scale);
            // imm8 0xf8 computes A | (B & C), i.e. copysign(0.5, y).
            let delta = _mm512_ternarylogic_epi32::<0xf8>(half, sign, _mm512_castps_si512(y));
            _mm512_cvttps_epi32(_mm512_add_ps(y, _mm512_castsi512_ps(delta)))
        };
        // PACKSSDW interleaves one qword from each source per 128-bit
        // lane. Sum the packed words before undoing that permutation.
        let packed = _mm512_packs_epi32(quant(a), quant(b));
        let sums = _mm512_madd_epi16(packed, _mm512_set1_epi16(8));
        let ordered = _mm512_permutexvar_epi64(order, packed);
        // SAFETY: 64 initialized bytes, read as 16 little-endian pairs.
        let pairs = unsafe { core::mem::transmute::<__m512i, [i32; 16]>(ordered) };
        slot.write(Input {
            pairs,
            correction: _mm512_reduce_add_epi32(sums),
            factor: peak / 32767.0,
        });
    }
    skipped
}

/// # Safety
/// Same CPU and state requirements as convert. No allocation or firmware I/O.
#[target_feature(enable = "avx512f,avx512bw")]
#[inline(never)]
pub(super) unsafe fn self_check() -> bool {
    // With peak 32767 the first group exercises half-integers and their
    // two closest neighbours, including the last pair of each SIMD lane.
    let mut src = [0.0f32; 64];
    let mut dst = [const { MaybeUninit::<Input>::uninit() }; 2];
    for (run, special) in [
        0.0,
        -0.0,
        f32::from_bits(1),
        f32::MIN_POSITIVE,
        f32::INFINITY,
        f32::NEG_INFINITY,
        f32::NAN,
        f32::MAX,
        0.25,
        -3.875,
        32767.0,
        -32767.0,
    ]
    .into_iter()
    .enumerate()
    {
        for (i, v) in src[..32].iter_mut().enumerate() {
            let base = [0.5f32, 1.5, 127.5, 16383.5, 32766.5][i % 5];
            let edge = f32::from_bits(base.to_bits() + ((i + run) % 3) as u32 - 1);
            *v = if (i + run) % 2 == 0 { edge } else { -edge };
        }
        src[run] = 32767.0;
        src[31 - run] = -32767.0;
        src[32..].fill(special);
        if (4..=9).contains(&run) {
            for i in 0..31 {
                src[32 + i] = (i as f32 - 13.25) * 0.078125;
            }
        }
        // SAFETY: two complete groups, under the caller's state guard.
        let skipped = unsafe { convert(&src, &mut dst) };
        let expected_skips = match run {
            0..=2 | 4..=6 => [1, 0],
            3 => [0, 1],
            _ => [0, 0],
        };
        if skipped != expected_skips {
            return false;
        }
        for (x, slot) in src.chunks_exact(32).zip(&dst) {
            let expected = Input::simultaneous(x);
            // SAFETY: convert initialized both output slots above.
            let actual = unsafe { slot.assume_init_ref() };
            if actual.pairs != expected.pairs
                || actual.correction != expected.correction
                || actual.factor.to_bits() != expected.factor.to_bits()
            {
                return false;
            }
        }
    }
    true
}

//! Single-position, 2048-column Twin variants on the original eight-row
//! panels. Hint the next pair's four streams only at the end of a pair.
use super::{finish, Activation, Block, Input, QKV_BLOCKS, QKV_COLS, QKV_TILE, ROWS, SCALES};
use core::arch::x86_64::*;

const PAIR: usize = QKV_TILE * 2;
const SCALE_BYTES: usize = QKV_BLOCKS * SCALES;
const _: () = assert!(QKV_BLOCKS == 64 && SCALE_BYTES + 128 <= QKV_TILE);

impl Input {
    /// Mode 5 keeps the Twin arithmetic. Mode 6 initializes the integer
    /// accumulators with a shared negative correction computed in registers.
    ///
    /// # Safety
    /// Requires the checked features and active lane guard of panels_q8_twin.
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    pub(in crate::qwen4) unsafe fn panels_q8_lead(
        &self,
        data: &[u8],
        out: &mut [f32],
        variant: u8,
    ) {
        assert!(matches!(variant, 5 | 6));
        if self.n != QKV_COLS {
            // SAFETY: same feature and guard requirements, original checks.
            return unsafe { self.panels_q8_twin(data, out) };
        }
        assert!(!self.k && self.q.len() >= QKV_COLS && self.d.len() >= QKV_BLOCKS);
        assert!(out.len() % ROWS == 0);
        assert_eq!((out.len() / ROWS).checked_mul(QKV_TILE), Some(data.len()));
        // SAFETY: one complete activation and equal counts of full tiles.
        unsafe {
            if variant == 6 {
                self.lead_twins::<true>(data, out);
            } else {
                self.lead_twins::<false>(data, out);
            }
        }
    }

    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    #[inline(never)]
    unsafe fn lead_twins<const NEGATIVE: bool>(&self, data: &[u8], out: &mut [f32]) {
        let (pairs, tail) = data.as_chunks::<PAIR>();
        let (rows, rest) = out.as_chunks_mut::<{ 2 * ROWS }>();
        for (n, (pair, y)) in pairs.iter().zip(rows).enumerate() {
            let mut even = [[_mm512_setzero_ps(); 2]; 2];
            let mut odd = [[_mm512_setzero_ps(); 2]; 2];
            for i in (0..QKV_BLOCKS - 2).step_by(2) {
                // SAFETY: both indices belong to this 64-block pair.
                unsafe {
                    self.lead_block::<NEGATIVE>(pair, i, &mut even);
                    self.lead_block::<NEGATIVE>(pair, i + 1, &mut odd);
                }
            }
            // Two blocks per tile left (1024 weight bytes). Hint the first
            // scale line and first two weight lines of each *next* tile.
            // Never cross the caller's worker, slab or guard boundary.
            if let Some(next) = pairs.get(n + 1) {
                for base in [0, QKV_TILE] {
                    // SAFETY: the entire next pair is present in this slice.
                    unsafe {
                        let p = next.as_ptr().add(base);
                        _mm_prefetch::<_MM_HINT_T0>(p.cast());
                        _mm_prefetch::<_MM_HINT_T0>(p.add(SCALE_BYTES).cast());
                        _mm_prefetch::<_MM_HINT_T0>(p.add(SCALE_BYTES + 64).cast());
                    }
                }
            }
            // SAFETY: complete final blocks, two disjoint eight-row stores.
            unsafe {
                self.lead_block::<NEGATIVE>(pair, QKV_BLOCKS - 2, &mut even);
                self.lead_block::<NEGATIVE>(pair, QKV_BLOCKS - 1, &mut odd);
                _mm256_storeu_ps(y.as_mut_ptr(), finish(even[0], odd[0]));
                _mm256_storeu_ps(y.as_mut_ptr().add(ROWS), finish(even[1], odd[1]));
            }
        }
        if !tail.is_empty() {
            // SAFETY: exactly one eight-row tile, no hint beyond its end.
            unsafe { self.panels_q8(tail, rest) };
        }
    }

    #[inline]
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    unsafe fn lead_block<const NEGATIVE: bool>(
        &self,
        pair: &[u8; PAIR],
        i: usize,
        sums: &mut [[__m512; 2]; 2],
    ) {
        let first = _mm512_setr_epi32(0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3);
        let last = _mm512_setr_epi32(4, 4, 4, 4, 5, 5, 5, 5, 6, 6, 6, 6, 7, 7, 7, 7);
        let (a, b) = pair.split_at(QKV_TILE);
        let (sa, wa) = a.split_at(SCALE_BYTES);
        let (sb, wb) = b.split_at(SCALE_BYTES);
        // SAFETY: caller checked the activation and i < QKV_BLOCKS.
        let mut x = unsafe { Activation::load::<false>(self, i, &[]) };
        if NEGATIVE {
            // One negation replaces four final subtractions. Each signed
            // dword is bounded by (128 + 255) * 8 * 128 before conversion.
            x.offset = _mm512_sub_epi32(_mm512_setzero_si512(), x.offset);
        }
        // SAFETY: both panels have all QKV_BLOCKS scales and weights.
        unsafe {
            Block::load(sa, wa, i).accumulate::<NEGATIVE>(x, first, last, &mut sums[0]);
            Block::load(sb, wb, i).accumulate::<NEGATIVE>(x, first, last, &mut sums[1]);
        }
    }
}

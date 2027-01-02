//! Eight Q8_0 rows per tile. Scales come first, then two groups of
//! eight 16-byte weight vectors per block. Weights are biased by 128.
use super::Input;
#[path = "combine.rs"]
mod combine;
#[path = "lead.rs"]
mod lead;
#[path = "mixer.rs"]
mod mixer;
#[path = "stride.rs"]
mod stride;
use core::arch::x86_64::*;
pub(in crate::qwen4) use mixer::Partial as MixPartial;

const ROWS: usize = 8;
const SCALES: usize = ROWS * 2;
const WEIGHTS: usize = ROWS * 32;
const QKV_COLS: usize = 2048;
const QKV_BLOCKS: usize = QKV_COLS / 32;
const QKV_TILE: usize = QKV_BLOCKS * (SCALES + WEIGHTS);

impl Input {
    /// An input or output projection tile for two independent positions.
    /// Invalid extents are rejected before either output is written.
    ///
    /// # Safety
    /// Requires the same checked features and active guard as panels_q8.
    /// Supply optional seeds in input order (self, other).
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    pub(in super::super) unsafe fn panels_q8_pair(
        &self,
        other: &Self,
        data: &[u8],
        out: &mut [[f32; 8]; 2],
        seeds: Option<(&[[i32; 4]], &[[i32; 4]])>,
    ) -> bool {
        let blocks = self.n / 32;
        let valid = |x: &Self| !x.k && x.n == self.n && x.q.len() >= x.n && x.d.len() >= blocks;
        if !matches!(self.n, 512 | QKV_COLS | 4096)
            || !valid(self)
            || !valid(other)
            || data.len() != blocks * (SCALES + WEIGHTS)
        {
            return false;
        }
        // Resolve the correction mode once, outside the K loop.
        match seeds {
            Some((a, b)) => {
                if blocks != QKV_BLOCKS || a.len() != QKV_BLOCKS || b.len() != QKV_BLOCKS {
                    return false;
                }
                // SAFETY: two inputs, one full tile and both tables fit.
                unsafe { self.pair_impl::<true, QKV_BLOCKS>(other, data, out, [a, b]) };
            }
            None => {
                // SAFETY: same bounds, no seed loads in this specialization.
                unsafe {
                    if blocks == 16 {
                        self.pair_impl::<false, 16>(other, data, out, [&[], &[]])
                    } else if blocks == QKV_BLOCKS {
                        self.pair_impl::<false, QKV_BLOCKS>(other, data, out, [&[], &[]])
                    } else {
                        self.pair_impl::<false, 128>(other, data, out, [&[], &[]])
                    }
                };
            }
        }
        true
    }

    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    #[inline(never)]
    unsafe fn pair_impl<const SEEDED: bool, const BLOCKS: usize>(
        &self,
        other: &Self,
        data: &[u8],
        out: &mut [[f32; 8]; 2],
        seeds: [&[[i32; 4]]; 2],
    ) {
        let (scales, weights) = data.split_at(BLOCKS * SCALES);
        let first = _mm512_setr_epi32(0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3);
        let last = _mm512_setr_epi32(4, 4, 4, 4, 5, 5, 5, 5, 6, 6, 6, 6, 7, 7, 7, 7);
        let mut even = [[_mm512_setzero_ps(); 2]; 2];
        let mut odd = [[_mm512_setzero_ps(); 2]; 2];
        for i in (0..BLOCKS).step_by(2) {
            // SAFETY: 16, 64 or 128 complete blocks per position, including both
            // parities, and (if used) 64 seeds for each.
            unsafe {
                let e = Block::load(scales, weights, i);
                e.apply::<SEEDED>(self, i, first, last, &mut even[0], seeds[0]);
                e.apply::<SEEDED>(other, i, first, last, &mut even[1], seeds[1]);
                let o = Block::load(scales, weights, i + 1);
                o.apply::<SEEDED>(self, i + 1, first, last, &mut odd[0], seeds[0]);
                o.apply::<SEEDED>(other, i + 1, first, last, &mut odd[1], seeds[1]);
            }
        }
        for p in 0..2 {
            // SAFETY: each position has its own complete eight-row result.
            unsafe { _mm256_storeu_ps(out[p].as_mut_ptr(), finish(even[p], odd[p])) };
        }
    }

    /// Apply one full eight-row input tile to all four positions.
    /// Keep the four independent even/odd trees, including their final
    /// reduction. A 4096-column group would exceed the guard's byte bound.
    ///
    /// # Safety
    /// Requires the checked wide features and a live SIMD state guard.
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    pub(in super::super) unsafe fn panels_q8_quad(
        inputs: &[Self; 4],
        data: &[u8],
        out: &mut [[f32; 8]; 4],
    ) -> bool {
        if data.len() != QKV_BLOCKS * (SCALES + WEIGHTS)
            || inputs
                .iter()
                .any(|x| x.k || x.n != QKV_COLS || x.q.len() < QKV_COLS || x.d.len() < QKV_BLOCKS)
        {
            return false;
        }
        // SAFETY: complete input lanes, scales, weights and output extent.
        unsafe { Self::quad_impl::<false>(inputs, data, out, [&[]; 4]) };
        true
    }

    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    #[inline(never)]
    pub(in super::super) unsafe fn panels_q8_quad_seeded(
        inputs: &[Self; 4],
        data: &[u8],
        out: &mut [[f32; 8]; 4],
        seeds: &[[i32; 4]],
    ) -> bool {
        if seeds.len() != 4 * QKV_BLOCKS
            || data.len() != QKV_TILE
            || inputs
                .iter()
                .any(|x| x.k || x.n != QKV_COLS || x.q.len() < QKV_COLS || x.d.len() < QKV_BLOCKS)
        {
            return false;
        }
        let by_input = core::array::from_fn(|i| &seeds[i * QKV_BLOCKS..][..QKV_BLOCKS]);
        // SAFETY: one complete table per input, including the last block.
        unsafe { Self::quad_impl::<true>(inputs, data, out, by_input) };
        true
    }

    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    #[inline(never)]
    unsafe fn quad_impl<const SEEDED: bool>(
        inputs: &[Self; 4],
        data: &[u8],
        out: &mut [[f32; 8]; 4],
        seeds: [&[[i32; 4]]; 4],
    ) {
        let (scales, weights) = data.split_at(QKV_BLOCKS * SCALES);
        let first = _mm512_setr_epi32(0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3);
        let last = _mm512_setr_epi32(4, 4, 4, 4, 5, 5, 5, 5, 6, 6, 6, 6, 7, 7, 7, 7);
        let mut even = [[_mm512_setzero_ps(); 2]; 4];
        let mut odd = even;
        for i in (0..QKV_BLOCKS).step_by(2) {
            // SAFETY: each parity has a complete block. The four independent
            // activation vectors share only their packed matrix block.
            unsafe {
                let e = Block::load(scales, weights, i);
                for p in 0..4 {
                    e.apply::<SEEDED>(&inputs[p], i, first, last, &mut even[p], seeds[p]);
                }
                let o = Block::load(scales, weights, i + 1);
                for p in 0..4 {
                    o.apply::<SEEDED>(&inputs[p], i + 1, first, last, &mut odd[p], seeds[p]);
                }
            }
        }
        for p in 0..4 {
            // SAFETY: one contiguous eight-row output per position.
            unsafe { _mm256_storeu_ps(out[p].as_mut_ptr(), finish(even[p], odd[p])) };
        }
    }

    /// One negative offset per integer lane, before any worker reads
    /// the table. Every block is overwritten, including zero blocks.
    ///
    /// # Safety
    /// Requires the same checked features and state guard as panels_q8.
    #[target_feature(enable = "avx2,avx512f,avx512vl,avx512vnni")]
    pub(in super::super) unsafe fn prepare_q8_seeds(&self, seeds: &mut [[i32; 4]]) -> bool {
        if self.k
            || !matches!(self.n, 256 | 512 | 2048 | 4096 | 8192)
            || self.q.len() < self.n
            || seeds.len() != self.n / 32
        {
            return false;
        }
        let sign = _mm256_set1_epi8(-128);
        for (q, dst) in self.q[..self.n].chunks_exact(32).zip(seeds) {
            // SAFETY: one complete Q8 activation block.
            let q = unsafe { _mm256_loadu_si256(q.as_ptr().cast()) };
            let p = _mm256_dpbusd_epi32(_mm256_setzero_si256(), sign, q);
            let sum = _mm_add_epi32(_mm256_castsi256_si128(p), _mm256_extracti128_si256::<1>(p));
            let seed = _mm_sub_epi32(_mm_setzero_si128(), sum);
            // SAFETY: dst holds four complete i32 lanes.
            unsafe { _mm_storeu_si128(dst.as_mut_ptr().cast(), seed) };
        }
        true
    }

    // super::super is crate::qwen4 here, and the root in compare_rows.rs.
    /// # Safety
    /// The caller checks AVX2, FMA, F16C and AVX-512F/VL/VNNI and keeps the
    /// current processor's wide state guard active for the whole operation.
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    #[inline]
    pub(in super::super) unsafe fn panels_q8(&self, data: &[u8], out: &mut [f32]) {
        // SAFETY: same requirements, original in-loop correction.
        unsafe { self.panels_q8_impl::<false, false>(data, out, &[]) }
    }

    /// # Safety
    /// As for panels_q8. Use the seeds prepared from this activation.
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    #[inline]
    pub(in super::super) unsafe fn panels_q8_seeded(
        &self,
        data: &[u8],
        out: &mut [f32],
        seeds: &[[i32; 4]],
    ) {
        // SAFETY: same requirements, correction prepared on the BSP.
        unsafe { self.panels_q8_impl::<true, false>(data, out, seeds) }
    }

    /// # Safety
    /// Same guarded features as panels_q8. Hints never leave this slice.
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    #[inline]
    pub(in super::super) unsafe fn panels_q8_fetch(&self, data: &[u8], out: &mut [f32]) {
        // SAFETY: same requirements, no correction table.
        unsafe { self.panels_q8_impl::<false, true>(data, out, &[]) }
    }

    /// # Safety
    /// Same guarded features as panels_q8. The caller's row and byte caps
    /// cover both tiles together. An unpaired tile uses the original path.
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    #[inline(never)]
    pub(in super::super) unsafe fn panels_q8_twin(&self, data: &[u8], out: &mut [f32]) {
        assert!(!self.k && matches!(self.n, 256 | 512 | 2048 | 4096 | 8192));
        let blocks = self.n / 32;
        let bytes = blocks * (SCALES + WEIGHTS);
        assert!(self.q.len() >= self.n && self.d.len() >= blocks);
        assert!(out.len() % ROWS == 0 && (out.len() / ROWS).checked_mul(bytes) == Some(data.len()));
        let first = _mm512_setr_epi32(0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3);
        let last = _mm512_setr_epi32(4, 4, 4, 4, 5, 5, 5, 5, 6, 6, 6, 6, 7, 7, 7, 7);
        let mut tiles = data.chunks_exact(2 * bytes);
        let mut rows = out.chunks_exact_mut(2 * ROWS);
        for (tile, y) in tiles.by_ref().zip(rows.by_ref()) {
            let (a, b) = tile.split_at(bytes);
            let (sa, wa) = a.split_at(blocks * SCALES);
            let (sb, wb) = b.split_at(blocks * SCALES);
            let mut even = [[_mm512_setzero_ps(); 2]; 2];
            let mut odd = [[_mm512_setzero_ps(); 2]; 2];
            for i in (0..blocks).step_by(2) {
                // SAFETY: widths have even block counts and each of the
                // two full tiles contains that many scale/weight blocks.
                unsafe {
                    let x = Activation::load::<false>(self, i, &[]);
                    Block::load(sa, wa, i).accumulate::<false>(x, first, last, &mut even[0]);
                    Block::load(sb, wb, i).accumulate::<false>(x, first, last, &mut even[1]);
                    let x = Activation::load::<false>(self, i + 1, &[]);
                    Block::load(sa, wa, i + 1).accumulate::<false>(x, first, last, &mut odd[0]);
                    Block::load(sb, wb, i + 1).accumulate::<false>(x, first, last, &mut odd[1]);
                }
            }
            // SAFETY: two non-overlapping halves of the full 16-row output.
            unsafe {
                _mm256_storeu_ps(y.as_mut_ptr(), finish(even[0], odd[0]));
                _mm256_storeu_ps(y.as_mut_ptr().add(ROWS), finish(even[1], odd[1]));
            }
        }
        if !tiles.remainder().is_empty() {
            // SAFETY: one complete tile, still inside the same lane guard.
            unsafe { self.panels_q8(tiles.remainder(), rows.into_remainder()) }
        }
    }

    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    #[inline(never)]
    unsafe fn panels_q8_impl<const SEEDED: bool, const FETCH: bool>(
        &self,
        data: &[u8],
        out: &mut [f32],
        seeds: &[[i32; 4]],
    ) {
        assert!(!self.k && matches!(self.n, 256 | 512 | 2048 | 4096 | 8192));
        let blocks = self.n / 32;
        assert!(self.q.len() >= self.n && self.d.len() >= blocks);
        assert!(!SEEDED || seeds.len() == blocks);
        let bytes = blocks * (SCALES + WEIGHTS);
        assert!(out.len() % ROWS == 0 && (out.len() / ROWS).checked_mul(bytes) == Some(data.len()));
        let first = _mm512_setr_epi32(0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3);
        let last = _mm512_setr_epi32(4, 4, 4, 4, 5, 5, 5, 5, 6, 6, 6, 6, 7, 7, 7, 7);
        for (tile, y) in data.chunks_exact(bytes).zip(out.chunks_exact_mut(ROWS)) {
            let (scales, weights) = tile.split_at(blocks * SCALES);
            let mut even = [_mm512_setzero_ps(); 2];
            let mut odd = [_mm512_setzero_ps(); 2];
            for i in (0..blocks).step_by(2) {
                if FETCH {
                    // One line per two blocks. Use a slice offset to avoid
                    // issuing hints into the next job or an unrelated page.
                    if let Some(p) = weights.get(i * WEIGHTS + 4096) {
                        _mm_prefetch::<_MM_HINT_T0>((p as *const u8).cast());
                    }
                }
                // SAFETY: the supported input widths all have an even
                // number of blocks. Both blocks lie in this exact tile.
                unsafe {
                    Block::load(scales, weights, i)
                        .apply::<SEEDED>(self, i, first, last, &mut even, seeds);
                    Block::load(scales, weights, i + 1).apply::<SEEDED>(
                        self,
                        i + 1,
                        first,
                        last,
                        &mut odd,
                        seeds,
                    );
                }
            }
            // SAFETY: a complete tile has exactly eight writable outputs.
            unsafe { _mm256_storeu_ps(y.as_mut_ptr(), finish(even, odd)) };
        }
    }
}

// Same tree as sum8. Each 128-bit quarter of 'pairs' holds
// [e0+e1, e2+e3, o0+o1, o2+o3] for one row. The next step
// gives [even_r, odd_r, even_(r+4), odd_(r+4)] for r=0..3.
#[inline]
#[target_feature(enable = "avx2,avx512f")]
fn finish(even: [__m512; 2], odd: [__m512; 2]) -> __m256 {
    let a = pairs(even[0], odd[0]);
    let b = pairs(even[1], odd[1]);
    let parity = pairs(a, b);
    let order = _mm512_setr_epi32(0, 4, 8, 12, 2, 6, 10, 14, 1, 5, 9, 13, 3, 7, 11, 15);
    let ordered = _mm512_permutexvar_ps(order, parity);
    let e = _mm512_castps512_ps256(ordered);
    let o = _mm256_castsi256_ps(_mm512_extracti64x4_epi64::<1>(_mm512_castps_si512(ordered)));
    _mm256_add_ps(e, o)
}

#[inline]
#[target_feature(enable = "avx512f")]
fn pairs(a: __m512, b: __m512) -> __m512 {
    _mm512_add_ps(
        _mm512_shuffle_ps::<0x88>(a, b),
        _mm512_shuffle_ps::<0xdd>(a, b),
    )
}

// The input and its bias correction are independent of the eight-row tile.
#[derive(Clone, Copy)]
struct Activation {
    lo: __m512i,
    hi: __m512i,
    offset: __m512i,
    dx: __m256,
}

impl Activation {
    #[inline]
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    unsafe fn load<const SEEDED: bool>(x: &Input, i: usize, seeds: &[[i32; 4]]) -> Self {
        // SAFETY: the caller checked x.n, i < x.n / 32 and both input extents.
        let (q, dx) = unsafe {
            (
                _mm256_loadu_si256(x.q.as_ptr().add(32 * i).cast()),
                _mm256_set1_ps(*x.d.as_ptr().add(i)),
            )
        };
        let lo = _mm512_broadcast_i32x4(_mm256_castsi256_si128(q));
        let hi = _mm512_broadcast_i32x4(_mm256_extracti128_si256::<1>(q));
        let offset = if SEEDED {
            // SAFETY: complete table checked by caller, -128 * sum(q).
            _mm512_broadcast_i32x4(unsafe { _mm_loadu_si128(seeds.as_ptr().add(i).cast()) })
        } else {
            // Positive 128 * sum(q), subtract after both unsigned dots.
            let p = _mm256_dpbusd_epi32(_mm256_setzero_si256(), _mm256_set1_epi8(-128), q);
            _mm512_broadcast_i32x4(_mm_add_epi32(
                _mm256_castsi256_si128(p),
                _mm256_extracti128_si256::<1>(p),
            ))
        };
        Self { lo, hi, dx, offset }
    }
}

// Only the weights and the converted weight scales can be shared between
// positions. In particular dx and the integer correction depend on x.
struct Block {
    scales: __m256,
    w0: __m512i,
    w1: __m512i,
    w2: __m512i,
    w3: __m512i,
}

impl Block {
    #[inline]
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    unsafe fn load(scales: &[u8], weights: &[u8], i: usize) -> Self {
        // SAFETY: the caller checked the entire tile, including the eight
        // binary16 scales and four weight vectors for this block.
        unsafe {
            let p = weights.as_ptr().add(i * WEIGHTS);
            Self {
                scales: _mm256_cvtph_ps(_mm_loadu_si128(scales.as_ptr().add(i * SCALES).cast())),
                w0: _mm512_loadu_si512(p.cast()),
                w1: _mm512_loadu_si512(p.add(64).cast()),
                w2: _mm512_loadu_si512(p.add(128).cast()),
                w3: _mm512_loadu_si512(p.add(192).cast()),
            }
        }
    }

    // Each 128-bit quarter owns a full row's four integer partial sums,
    // including both 16-byte halves. Both modes keep the original order.
    #[inline]
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    unsafe fn apply<const SEEDED: bool>(
        &self,
        x: &Input,
        i: usize,
        first: __m512i,
        last: __m512i,
        acc: &mut [__m512; 2],
        seeds: &[[i32; 4]],
    ) {
        // SAFETY: the caller checked the full block and optional seed.
        let x = unsafe { Activation::load::<SEEDED>(x, i, seeds) };
        self.accumulate::<SEEDED>(x, first, last, acc);
    }

    #[inline]
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    fn accumulate<const SEEDED: bool>(
        &self,
        x: Activation,
        first: __m512i,
        last: __m512i,
        acc: &mut [__m512; 2],
    ) {
        let Activation { lo, hi, offset, dx } = x;
        // (128+255)*8*127 still fits exactly in a signed dword.
        let init = if SEEDED {
            offset
        } else {
            _mm512_setzero_si512()
        };
        let a = _mm512_dpbusd_epi32(init, self.w0, lo);
        let b = _mm512_dpbusd_epi32(init, self.w1, lo);
        let a = _mm512_dpbusd_epi32(a, self.w2, hi);
        let b = _mm512_dpbusd_epi32(b, self.w3, hi);
        let (a, b) = if SEEDED {
            (a, b)
        } else {
            (_mm512_sub_epi32(a, offset), _mm512_sub_epi32(b, offset))
        };
        self.scale([a, b], dx, first, last, acc);
    }

    #[inline]
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    fn scale(
        &self,
        [a, b]: [__m512i; 2],
        dx: __m256,
        first: __m512i,
        last: __m512i,
        acc: &mut [__m512; 2],
    ) {
        // Both permute indices use only the low eight initialized lanes.
        let d = _mm512_castps256_ps512(_mm256_mul_ps(self.scales, dx));
        acc[0] = _mm512_fmadd_ps(
            _mm512_permutexvar_ps(first, d),
            _mm512_cvtepi32_ps(a),
            acc[0],
        );
        acc[1] = _mm512_fmadd_ps(
            _mm512_permutexvar_ps(last, d),
            _mm512_cvtepi32_ps(b),
            acc[1],
        );
    }
}

#[cfg(all(test, not(target_os = "uefi")))]
mod tests {
    use super::*;
    use alloc::vec;

    fn supported() -> bool {
        extern crate std;
        std::is_x86_feature_detected!("avx2")
            && std::is_x86_feature_detected!("fma")
            && std::is_x86_feature_detected!("f16c")
            && std::is_x86_feature_detected!("avx512f")
            && std::is_x86_feature_detected!("avx512vl")
            && std::is_x86_feature_detected!("avx512vnni")
    }

    #[test]
    fn four_inputs_validate_the_last_position_and_extent_before_storing() {
        if !supported() {
            return;
        }
        let storage = vec![0; QKV_TILE + 1];
        let mut inputs: [Input; 4] = core::array::from_fn(|_| Input::new());
        let mut out = [[17.; ROWS]; 4];
        for input in &mut inputs {
            input.prepare(&[1.; QKV_COLS], false).unwrap();
        }
        // SAFETY: supported OS/CPU, all invalid shapes rejected before access.
        unsafe {
            for bad in [&storage[..QKV_TILE - 1], &storage] {
                assert!(!Input::panels_q8_quad(&inputs, bad, &mut out));
            }
            for bad in [512, 4096, QKV_COLS] {
                inputs[3].prepare(&vec![1.; bad], bad == QKV_COLS).unwrap();
                assert!(!Input::panels_q8_quad(&inputs, &storage[1..], &mut out));
            }
            inputs[3].prepare(&[1.; QKV_COLS], false).unwrap();
            inputs[3].d = vec![0.; QKV_BLOCKS - 1].into_boxed_slice();
            assert!(!Input::panels_q8_quad(&inputs, &storage[1..], &mut out));
        }
        assert_eq!(out, [[17.; ROWS]; 4]);
    }

    #[test]
    fn pair_rejects_bad_dimensions_without_partial_output() {
        if !supported() {
            return;
        }
        assert_eq!(QKV_TILE, 17408);
        let storage = vec![0u8; QKV_TILE + 1];
        let tile = &storage[..QKV_TILE];
        let mut x = Input::new();
        let mut y = Input::new();
        let mut out = [[17.; ROWS], [-3.; ROWS]];
        let sentinel = out;
        let table = [[0; 4]; QKV_BLOCKS + 1];
        let good = &table[..QKV_BLOCKS];
        let short = &table[..QKV_BLOCKS - 1];
        x.prepare(&[0.; QKV_COLS], false).unwrap();
        // SAFETY: supported OS/CPU. Rejected shapes are checked before
        // entering the tile loop, including only one valid activation.
        unsafe {
            assert!(!x.panels_q8_pair(&y, tile, &mut out, None));
            y.prepare(&[0.; 512], false).unwrap();
            assert!(!y.panels_q8_pair(&x, tile, &mut out, None));
            y.prepare(&[0.; QKV_COLS], true).unwrap();
            assert!(!x.panels_q8_pair(&y, tile, &mut out, None));
            y.prepare(&[0.; QKV_COLS], false).unwrap();
            assert!(!x.panels_q8_pair(&y, &tile[1..], &mut out, None));
            assert!(!x.panels_q8_pair(&y, &storage, &mut out, None));
            for bad in [short, &table[..]] {
                assert!(!x.panels_q8_pair(&y, tile, &mut out, Some((bad, good))));
                assert!(!x.panels_q8_pair(&y, tile, &mut out, Some((good, bad))));
            }
            y.d = vec![0.; QKV_BLOCKS - 1].into_boxed_slice();
            assert!(!x.panels_q8_pair(&y, tile, &mut out, None));
            x.q = vec![0; QKV_COLS - 1].into_boxed_slice();
            assert!(!x.panels_q8_pair(&x, tile, &mut out, None));
        }
        assert_eq!(out, sentinel);
    }

    #[test]
    fn pair_shares_only_weights_and_matches_both_single_modes() {
        if !supported() {
            return;
        }
        let mut storage = vec![0u8; QKV_TILE + 1];
        let tile = &mut storage[1..]; // Both scales and weights are unaligned.
        let mut raw = vec![0u8; QKV_TILE];
        let stride = QKV_BLOCKS * 34;
        for (r, row) in raw.chunks_exact_mut(stride).enumerate() {
            for (i, b) in row.chunks_exact_mut(34).enumerate() {
                let h = [0x3555u16, 0xbc01, 0x8001, 1, 0, 0x3c01, 0xa540, 0x4131][(3 * i + r) % 8];
                b[..2].copy_from_slice(&h.to_le_bytes());
                let off = i * SCALES + 2 * r;
                tile[off..off + 2].copy_from_slice(&b[..2]);
                for (j, w) in b[2..].iter_mut().enumerate() {
                    *w = match (i + j + r) % 7 {
                        0 => 0x80,
                        1 => 0x7f,
                        2 => 0,
                        _ => (i * 17 + j * 91 + r * 23) as u8,
                    };
                    let p = QKV_BLOCKS * SCALES + i * WEIGHTS + (j / 16) * 128 + r * 16 + j % 16;
                    tile[p] = *w ^ 0x80;
                }
            }
        }
        let mut x = Input::new();
        let mut y = Input::new();
        let mut sx = [[0; 4]; QKV_BLOCKS];
        let mut sy = [[0; 4]; QKV_BLOCKS];
        let a = core::array::from_fn::<_, QKV_COLS, _>(|j| {
            ((j * 47 % 255) as f32 - 127.) / (1 + j / 32 % 7) as f32
        });
        x.prepare(&a, false).unwrap();
        for case in 0..4 {
            let b = core::array::from_fn::<_, QKV_COLS, _>(|j| match case {
                0 => 0.,
                1 => a[j] * 4., // same quantized bytes, different scales
                2 => -a[j],     // same scales, opposite signs and correction
                _ => {
                    if j % 19 < 7 {
                        -127.
                    } else {
                        127.
                    }
                }
            });
            y.prepare(&b, false).unwrap();
            // SAFETY: supported OS/CPU and two complete activation blocks.
            unsafe {
                assert!(x.prepare_q8_seeds(&mut sx));
                assert!(y.prepare_q8_seeds(&mut sy));
            }
            for (lhs, rhs, sl, sr) in [(&x, &y, &sx, &sy), (&y, &x, &sy, &sx)] {
                let mut pair = [[f32::NAN; ROWS]; 2];
                let mut seeded = [[f32::NAN; ROWS]; 2];
                // SAFETY: one checked tile and seeds in position order.
                unsafe {
                    assert!(lhs.panels_q8_pair(rhs, tile, &mut pair, None));
                    assert!(lhs.panels_q8_pair(rhs, tile, &mut seeded, Some((sl, sr))));
                }
                for (p, (input, seeds)) in [(lhs, sl), (rhs, sr)].into_iter().enumerate() {
                    let mut single = [f32::NAN; ROWS];
                    let mut single_seeded = [f32::NAN; ROWS];
                    // SAFETY: same checked full tile and position-specific table.
                    unsafe {
                        input.panels_q8(tile, &mut single);
                        input.panels_q8_seeded(tile, &mut single_seeded, seeds);
                    }
                    for (r, row) in raw.chunks_exact(stride).enumerate() {
                        let expected = input.dot(row).to_bits();
                        assert_eq!(single[r].to_bits(), expected);
                        assert_eq!(single_seeded[r].to_bits(), expected);
                        assert_eq!(pair[p][r].to_bits(), expected, "case={case} p={p} r={r}");
                        assert_eq!(
                            seeded[p][r].to_bits(),
                            expected,
                            "seeded case={case} p={p} r={r}"
                        );
                    }
                }
            }
        }
    }

    #[test]
    fn seed_builder_rejects_invalid_input_and_extent_before_writing() {
        if !supported() {
            return;
        }
        let mut x = Input::new();
        let mut table = [[17; 4]; 9];
        // SAFETY: supported OS/CPU. Invalid input shapes are rejected
        // before any load or store.
        unsafe {
            assert!(!x.prepare_q8_seeds(&mut table[..8]));
            x.prepare(&[1.; 256], true).unwrap();
            assert!(!x.prepare_q8_seeds(&mut table[..8]));
            x.prepare(&[1.; 256], false).unwrap();
            assert!(!x.prepare_q8_seeds(&mut table[..7]));
            assert!(!x.prepare_q8_seeds(&mut table));
            assert_eq!(table, [[17; 4]; 9]);
            assert!(x.prepare_q8_seeds(&mut table[..8]));
            assert_eq!(table[..8], [[-130048; 4]; 8]);
            x.prepare(&[0.; 256], false).unwrap();
            assert!(x.prepare_q8_seeds(&mut table[..8]));
            assert_eq!(table[..8], [[0; 4]; 8]);
            assert_eq!(table[8], [17; 4]);
        }
    }

    #[test]
    fn panels_match_original_rows_for_all_widths_and_signs() {
        if !supported() {
            return;
        }
        // Deliberately construct the expected rows in GGUF order. Every
        // scale position and both groups of 16 columns vary independently.
        // Two complete pairs to exercise the next-pair hints, then one tile.
        const N: usize = 40;
        let mut input = Input::new();
        let mut seed = 0x8ff1_7aa5u32;
        let mut random = || {
            seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
            (seed >> 24) as u8
        };
        for n in [256, 512, 2048, 4096, 8192] {
            let blocks = n / 32;
            let stride = blocks * 34;
            let mut raw = vec![0u8; N * stride];
            let mut storage = vec![0u8; 1 + raw.len()];
            let packed = &mut storage[1..];
            let mut x = vec![0.0; n];
            let mut seeds = vec![[i32::MAX; 4]; blocks];
            for case in 0..4 {
                for (i, v) in x.iter_mut().enumerate() {
                    *v = match case {
                        0 => 0.0,
                        1 => -127.0,
                        2 => {
                            if i % 17 < 6 {
                                -127.0
                            } else {
                                127.0
                            }
                        }
                        _ => (random() as i8 as f32) / (1 + (i / 32) % 5) as f32,
                    };
                }
                input.prepare(&x, false).unwrap();
                // SAFETY: supported OS/CPU, all input blocks prepared.
                assert!(unsafe { input.prepare_q8_seeds(&mut seeds) });
                for (q, seed) in input.q[..n].chunks_exact(32).zip(&seeds) {
                    let mut offsets = [0; 4];
                    for (j, &v) in q.iter().enumerate() {
                        offsets[(j / 4) % 4] -= 128 * i32::from(v);
                    }
                    assert_eq!(*seed, offsets);
                }
                let mut expected = [0.0f32; N];
                for (r, row) in raw.chunks_exact_mut(stride).enumerate() {
                    let base = (r / 8) * stride * 8;
                    for (i, block) in row.chunks_exact_mut(34).enumerate() {
                        let scales = [0x3c01u16, 0xbbd7, 1, 0x8001, 0x4055, 0x241d, 0x3000, 0];
                        let h = scales[(i * 3 + r + r / 8) % scales.len()];
                        block[..2].copy_from_slice(&h.to_le_bytes());
                        let at = base + i * 16 + 2 * (r % 8);
                        packed[at..at + 2].copy_from_slice(&block[..2]);
                        let mut signed = [0; 4];
                        let mut biased = seeds[i];
                        for (j, w) in block[2..].iter_mut().enumerate() {
                            *w = match case {
                                1 => 0x80,
                                2 => [0x80, 0xff, 0, 1, 0x7f][(i + j + r) % 5],
                                _ => random(),
                            };
                            let column = (j / 16) * 128 + (r % 8) * 16 + j % 16;
                            packed[base + blocks * 16 + i * 256 + column] = *w ^ 0x80;
                            let v = i32::from(input.q[i * 32 + j]);
                            signed[(j / 4) % 4] += i32::from(*w as i8) * v;
                            biased[(j / 4) % 4] += i32::from(*w ^ 0x80) * v;
                        }
                        assert_eq!(signed, biased);
                    }
                    expected[r] = input.dot(row);
                }
                let mut got = [f32::NAN; N + 2];
                let mut seeded = [f32::NAN; N + 2];
                // SAFETY: supported OS/CPU, all tiles prepared in full.
                unsafe {
                    input.panels_q8(packed, &mut got[1..=N]);
                    input.panels_q8_seeded(packed, &mut seeded[1..=N], &seeds);
                }
                assert!(got[0].is_nan() && got[N + 1].is_nan());
                assert!(seeded[0].is_nan() && seeded[N + 1].is_nan());
                for variant in [5, 6] {
                    for count in (0..=N).step_by(ROWS) {
                        let mut lead = [f32::NAN; N + 2];
                        // SAFETY: host feature checks above, only whole packed tiles.
                        unsafe {
                            input.panels_q8_lead(
                                &packed[..count * stride],
                                &mut lead[1..][..count],
                                variant,
                            );
                        }
                        assert!(lead[0].is_nan() && lead[count + 1..].iter().all(|v| v.is_nan()));
                        for (r, &v) in expected[..count].iter().enumerate() {
                            assert_eq!(
                                lead[r + 1].to_bits(),
                                v.to_bits(),
                                "lead={variant}, n={n}, case={case}, count={count}, row={r}"
                            );
                        }
                    }
                }
                for (r, &v) in expected.iter().enumerate() {
                    assert_eq!(
                        seeded[r + 1].to_bits(),
                        v.to_bits(),
                        "seeded n={n}, case={case}, row={r}"
                    );
                    assert_eq!(
                        got[r + 1].to_bits(),
                        v.to_bits(),
                        "n={n}, case={case}, row={r}"
                    );
                }
            }
        }
    }
}

impl Input {
    /// Adjacent scales and two adjacent eight-row tiles. Reuse the twin
    /// kernel's signed correction, floating-point order and reduction tree.
    ///
    /// # Safety
    /// Requires the guarded CPU features of panels_q8_twin on this lane.
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    #[inline(never)]
    pub(in super::super) unsafe fn panels_q8_line(&self, data: &[u8], out: &mut [f32]) {
        assert!(!self.k && matches!(self.n, 256 | 512 | 2048 | 4096 | 8192));
        let blocks = self.n / 32;
        let bytes = blocks * 544;
        assert!(self.q.len() >= self.n && self.d.len() >= blocks);
        assert!(out.len() % 16 == 0 && (out.len() / 16).checked_mul(bytes) == Some(data.len()));
        let first = _mm512_setr_epi32(0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3);
        let last = _mm512_setr_epi32(4, 4, 4, 4, 5, 5, 5, 5, 6, 6, 6, 6, 7, 7, 7, 7);
        for (pair, y) in data.chunks_exact(bytes).zip(out.chunks_exact_mut(16)) {
            let mut even = [[_mm512_setzero_ps(); 2]; 2];
            let mut odd = [[_mm512_setzero_ps(); 2]; 2];
            for (i, b) in pair.chunks_exact(1088).enumerate() {
                // SAFETY: complete pairs of activation blocks. The leading
                // 64 bytes hold four scales sets, the remaining 1024 bytes
                // four unsigned 8 x 32 weight blocks in the same order.
                unsafe {
                    let (s, w) = b.split_at(64);
                    let e = Activation::load::<false>(self, 2 * i, &[]);
                    Block::load(s, w, 0).accumulate::<false>(e, first, last, &mut even[0]);
                    Block::load(s, w, 1).accumulate::<false>(e, first, last, &mut even[1]);
                    let o = Activation::load::<false>(self, 2 * i + 1, &[]);
                    Block::load(s, w, 2).accumulate::<false>(o, first, last, &mut odd[0]);
                    Block::load(s, w, 3).accumulate::<false>(o, first, last, &mut odd[1]);
                }
            }
            // SAFETY: nonoverlapping 8-row halves of a 16-row output.
            unsafe {
                _mm256_storeu_ps(y.as_mut_ptr(), finish(even[0], odd[0]));
                _mm256_storeu_ps(y.as_mut_ptr().add(8), finish(even[1], odd[1]));
            }
        }
    }
}

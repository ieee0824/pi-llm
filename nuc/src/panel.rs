//! Pi-style group-local storage in a scratch image. Codes stay at 4 bits.
//! A panel holds four vectors, then one group multiplier per row.
//! For each row, two u16 lanes contain the even and odd columns of 8 codes.
use crate::model::{Format, Kernel};
use alloc::vec::Vec;
use core::cell::{Cell, RefCell};
#[cfg(target_arch = "x86_64")]
mod avx;
#[cfg(all(target_arch = "x86_64", any(test, target_os = "uefi", nuc_gpu_lab)))]
pub(crate) use avx::timestamp;
#[cfg(all(feature = "qwen4", target_arch = "x86_64", target_os = "uefi"))]
pub(crate) use avx::Q4Cpu;
#[cfg(target_arch = "x86_64")]
pub(crate) use avx::{wide_available, with_wide_state};
mod auxiliary;
mod bytes;
mod leading;
pub(crate) use auxiliary::Small;
#[cfg(all(target_arch = "x86_64", any(test, target_os = "uefi")))]
mod quant512;
use leading::Leading;
#[cfg(all(feature = "native-head", any(test, target_os = "uefi")))]
pub(crate) mod eu_head;
#[cfg(all(feature = "native-eu", any(test, target_os = "uefi")))]
pub(crate) mod eu_tile;
#[cfg(all(target_os = "uefi", target_arch = "x86_64"))]
pub mod micro;
mod ports;
#[cfg(any(target_os = "uefi", test))]
mod profile;
#[cfg(target_os = "uefi")]
pub use profile::Profile;
#[cfg(all(feature = "host-gpu", not(target_os = "uefi")))]
pub mod projection;
pub use ports::Port;
pub(crate) use ports::Trial;
#[cfg(all(target_arch = "x86_64", any(test, target_os = "uefi", nuc_gpu_lab)))]
mod pool;
use core::sync::atomic::{AtomicU32, AtomicUsize, Ordering};
#[cfg(nuc_gpu_lab)]
pub use pool::check_host_pool;
#[cfg(target_os = "uefi")]
pub use pool::probe;
#[cfg(all(feature = "qwen4", target_arch = "x86_64", target_os = "uefi"))]
pub(crate) use pool::Q4Pool;
#[cfg(all(target_arch = "x86_64", target_os = "uefi"))]
pub fn vnni_supported() -> bool {
    avx::vnni_supported()
}

#[cfg(all(target_arch = "x86_64", target_os = "uefi"))]
pub fn vbmi_supported() -> bool {
    avx::vbmi_supported()
}
#[cfg(target_os = "uefi")]
use uefi::{boot, proto::pi::mp::MpServices};

fn stride(f: Format) -> usize {
    64 + 4 * f.scale_size()
}

pub fn prepare(format: Format, src: &[u8], dst: &mut [u8]) -> Result<(), &'static str> {
    prepare_for(format, src, dst, false)
}

pub fn prepare_for(
    format: Format,
    src: &[u8],
    dst: &mut [u8],
    block: bool,
) -> Result<(), &'static str> {
    prepare_layout(format, src, dst, if block { 8 } else { 4 })
}

pub fn prepare_layout(
    format: Format,
    src: &[u8],
    dst: &mut [u8],
    lanes: usize,
) -> Result<(), &'static str> {
    if !matches!(lanes, 4 | 8 | 16) || (lanes == 16 && format != Format::QW41Coder3) {
        return Err("panel layout");
    }
    if dst.len() != format.size() {
        return Err("panel size");
    }
    let mut copied = 0;
    format.walk(src, |offset, rows, cols, matrix| {
        dst[copied..offset].copy_from_slice(&src[copied..offset]);
        copied = offset + matrix.len();
        let out = &mut dst[offset..copied];
        if lanes == 16 {
            pack_rows::<16>(format, matrix, rows, cols, out);
        } else if lanes == 8 {
            pack_rows::<8>(format, matrix, rows, cols, out);
        } else {
            pack(format, matrix, rows, cols, out);
        }
    })?;
    dst[copied..].copy_from_slice(&src[copied..]);
    Ok(())
}

pub(crate) fn pack(format: Format, src: &[u8], rows: usize, cols: usize, dst: &mut [u8]) {
    pack_rows::<4>(format, src, rows, cols, dst);
}

fn pack_rows<const R: usize>(format: Format, src: &[u8], rows: usize, cols: usize, dst: &mut [u8]) {
    assert!(matches!(R, 4 | 8 | 16) && rows % 16 == 0 && cols % 32 == 0);
    let width = format.scale_size();
    let groups = cols / 32;
    let (codes, scales) = src.split_at(rows * cols / 2);
    for (i, panel) in dst.chunks_exact_mut(stride(format) * (R / 4)).enumerate() {
        let row = i / groups * R;
        let group = i % groups;
        let head = row / 16 * cols * 8 + group * 256 + row % 16 * 4;
        for lane in 0..R {
            for octet in 0..4 {
                let p = head + octet * 64 + lane * 4;
                let q = &codes[p..p + 4];
                let o = (octet * R + lane) * 4;
                for j in 0..2 {
                    panel[o + 2 * j] = (q[j] & 15) | (q[j + 2] << 4);
                    panel[o + 2 * j + 1] = (q[j] >> 4) | (q[j + 2] & 0xf0);
                }
            }
            let p = ((row + lane) * groups + group) * width;
            let o = 16 * R + lane * width;
            panel[o..o + width].copy_from_slice(&scales[p..p + width]);
        }
    }
}

fn scale(panel: &[u8], lane: usize, lanes: usize) -> f32 {
    let b = &panel[16 * lanes..];
    if b.len() == 4 * lanes {
        f32::from_le_bytes(b[4 * lane..4 * lane + 4].try_into().unwrap())
    } else {
        f32::from_bits(
            u32::from(u16::from_le_bytes(
                b[2 * lane..2 * lane + 2].try_into().unwrap(),
            )) << 16,
        )
    }
}

fn code(panel: &[u8], lane: usize, c: usize, lanes: usize) -> i32 {
    let pos = (c / 8 * lanes + lane) * 4 + c % 2 * 2 + c % 8 / 4;
    ((panel[pos] >> (c % 4 / 2 * 4)) & 15) as i32
}

pub(crate) fn extract(format: Format, packed: &[u8], row: usize, dst: &mut [f32], lanes: usize) {
    assert!(matches!(lanes, 4 | 8 | 16));
    let size = stride(format) * (lanes / 4);
    let start = row / lanes * (dst.len() / 32) * size;
    let lane = row % lanes;
    for (d, panel) in dst
        .chunks_exact_mut(32)
        .zip(packed[start..].chunks_exact(size))
    {
        let factor = scale(panel, lane, lanes);
        for (c, v) in d.iter_mut().enumerate() {
            *v = (code(panel, lane, c, lanes) - 8) as f32 * factor;
        }
    }
}

// Per input group, broadcast a pair of signed activations to four rows.
// Using unsigned weight codes avoids a subtraction for every unpacked value.
// Even 32*15*32767 fits in i32. Correct the zero point before conversion.
#[repr(C)]
pub(crate) struct Input {
    pairs: [i32; 16],
    correction: i32,
    factor: f32,
}

impl Input {
    // Use the same magnitude, multiplier and round-away-from-zero rule as
    // new(). SSE2 is always available on x64 and needs no extra AP state.
    #[cfg(target_arch = "x86_64")]
    fn simultaneous(src: &[f32]) -> Self {
        use core::arch::x86_64::*;
        assert_eq!(src.len(), 32);
        // SAFETY: each iteration reads eight of 32 floats and writes four
        // of 16 packed pairs. All loads and stores allow unaligned addresses.
        unsafe {
            let sign = _mm_set1_ps(-0.);
            let mut hi = _mm_setzero_ps();
            for a in src.chunks_exact(4) {
                // The second operand wins on NaN, as in max(peak, abs(x)).
                hi = _mm_max_ps(_mm_andnot_ps(sign, _mm_loadu_ps(a.as_ptr())), hi);
            }
            hi = _mm_max_ps(hi, _mm_shuffle_ps::<0x4e>(hi, hi));
            hi = _mm_max_ps(hi, _mm_shuffle_ps::<0xb1>(hi, hi));
            let peak = _mm_cvtss_f32(hi);
            if peak == 0. {
                return Self {
                    pairs: [0; 16],
                    correction: 0,
                    factor: 0.,
                };
            }
            let inv = 32767. / peak;
            if !peak.is_finite() || !inv.is_finite() {
                return Self::new(src);
            }
            let scale = _mm_set1_ps(inv);
            let quant = |p| {
                let y = _mm_mul_ps(_mm_loadu_ps(p), scale);
                let delta = _mm_or_ps(_mm_set1_ps(0.5), _mm_and_ps(y, sign));
                // Rust's float-to-int conversion maps NaN to zero.
                _mm_cvttps_epi32(_mm_and_ps(_mm_add_ps(y, delta), _mm_cmpord_ps(y, y)))
            };
            let mut pairs = [0; 16];
            let mut correction = _mm_setzero_si128();
            for (a, b) in src.chunks_exact(8).zip(pairs.chunks_exact_mut(4)) {
                let q = _mm_packs_epi32(quant(a.as_ptr()), quant(a.as_ptr().add(4)));
                _mm_storeu_si128(b.as_mut_ptr().cast(), q);
                correction = _mm_add_epi32(correction, _mm_madd_epi16(q, _mm_set1_epi16(8)));
            }
            let mut parts = [0i32; 4];
            _mm_storeu_si128(parts.as_mut_ptr().cast(), correction);
            Self {
                pairs,
                correction: parts.iter().sum(),
                factor: peak / 32767.,
            }
        }
    }

    fn new(src: &[f32]) -> Self {
        let peak = src.iter().fold(0f32, |a, v| a.max(v.abs()));
        let factor = peak / 32767.;
        let inv = if peak > 0.0 { 32767. / peak } else { 0.0 };
        let mut input = Self {
            pairs: [0; 16],
            correction: 0,
            factor,
        };
        for (dst, pair) in input.pairs.iter_mut().zip(src.chunks_exact(2)) {
            let quant = |v: f32| {
                if peak == 0. {
                    return 0i16;
                }
                let y = if inv.is_finite() {
                    v * inv
                } else {
                    v / peak * 32767.
                };
                (y + 0.5f32.copysign(y)) as i16
            };
            let x = quant(pair[0]);
            let y = quant(pair[1]);
            *dst = (x as u16 as i32) | ((y as i32) << 16);
            input.correction += 8 * (i32::from(x) + i32::from(y));
        }
        input
    }
}

#[cfg(any(test, not(target_arch = "x86_64")))]
fn scalar<const N: usize>(
    panels: &[u8],
    size: usize,
    input: &[Input],
    groups: usize,
    lanes: usize,
    base: usize,
) -> [[f32; 4]; N] {
    let mut out = [[0.; 4]; N];
    for (g, panel) in panels.chunks_exact(size).enumerate() {
        for k in 0..N {
            let x = &input[k * groups + g];
            for lane in 0..4 {
                let mut sum = 0i32;
                for c in 0..32 {
                    let a = (x.pairs[c / 2] >> (c % 2 * 16)) as i16 as i32;
                    sum += (code(panel, base + lane, c, lanes) - 8) * a;
                }
                out[k][lane] += (sum as f32 * x.factor) * scale(panel, base + lane, lanes);
            }
        }
    }
    out
}

// Reuse 16 pre-broadcast pairs for each four rows of every input group.
#[repr(align(16))]
#[cfg_attr(not(target_arch = "x86_64"), allow(dead_code))]
struct Wide([[i32; 4]; 16]);

#[cfg(target_arch = "x86_64")]
#[inline(always)]
fn product<const N: usize, const WIDE: bool, const LANES: usize>(
    panels: &[u8],
    size: usize,
    input: &[Input],
    groups: usize,
    wide: &[Wide],
    base: usize,
) -> [[f32; 4]; N] {
    use core::arch::x86_64::*;
    assert!(matches!(LANES, 4 | 8 | 16) && base + 4 <= LANES);
    assert!(size == 18 * LANES || size == 20 * LANES);
    assert!(input.len() >= groups * N && panels.len() == groups * size);
    assert!(!WIDE || wide.len() >= groups * N);
    // SAFETY: SSE2 is part of the x64 target. All loads are unaligned and
    // contained in the checked panel, all stores in out.
    unsafe {
        let mask = _mm_set1_epi16(15);
        let mut acc = [_mm_setzero_ps(); N];
        for (g, p) in panels.chunks_exact(size).enumerate() {
            let mut sum = [_mm_setzero_si128(); N];
            let mut kx = [0usize; N];
            for k in 0..N {
                kx[k] = k * groups + g;
                sum[k] = _mm_set1_epi32(-input[kx[k]].correction);
            }
            for i in 0..4 {
                let bits = _mm_loadu_si128(p.as_ptr().add((i * LANES + base) * 4).cast());
                let planes = [
                    _mm_and_si128(bits, mask),
                    _mm_and_si128(_mm_srli_epi16::<4>(bits), mask),
                    _mm_and_si128(_mm_srli_epi16::<8>(bits), mask),
                    _mm_srli_epi16::<12>(bits),
                ];
                for k in 0..N {
                    let a = &input[kx[k]].pairs;
                    for j in 0..4 {
                        let pair = if WIDE {
                            _mm_loadu_si128(wide[kx[k]].0[4 * i + j].as_ptr().cast())
                        } else {
                            _mm_set1_epi32(a[4 * i + j])
                        };
                        sum[k] = _mm_add_epi32(sum[k], _mm_madd_epi16(planes[j], pair));
                    }
                }
            }
            let ptr = p.as_ptr().add(16 * LANES);
            let scales = if size == 20 * LANES {
                _mm_loadu_ps(ptr.add(4 * base).cast())
            } else {
                let b = _mm_loadl_epi64(ptr.add(2 * base).cast());
                _mm_castsi128_ps(_mm_unpacklo_epi16(_mm_setzero_si128(), b))
            };
            for k in 0..N {
                let v = _mm_mul_ps(_mm_cvtepi32_ps(sum[k]), _mm_set1_ps(input[kx[k]].factor));
                acc[k] = _mm_add_ps(acc[k], _mm_mul_ps(v, scales));
            }
        }
        let mut out = [[0.; 4]; N];
        for k in 0..N {
            _mm_storeu_ps(out[k].as_mut_ptr(), acc[k]);
        }
        out
    }
}
#[derive(Clone, Copy, Debug, Default)]
pub struct VectorStats {
    pub entered: usize,
    pub changed: usize,
    pub restored: usize,
    pub skipped: usize,
    pub rows: usize,
}

#[derive(Clone, Copy, Debug, Default)]
pub struct PoolStats {
    pub width: usize,
    pub rows: [usize; 4], // APs in arrival order, then BSP
    pub overlap: usize,
    pub bsp_calls: usize,
}

#[derive(Default)]
struct Vectors {
    #[cfg(target_arch = "x86_64")]
    broken: core::sync::atomic::AtomicBool,
    entered: AtomicUsize,
    changed: AtomicUsize,
    restored: AtomicUsize,
    skipped: AtomicUsize,
    rows: AtomicUsize,
}

impl Vectors {
    fn snapshot(&self) -> VectorStats {
        VectorStats {
            entered: self.entered.load(Ordering::Relaxed),
            changed: self.changed.load(Ordering::Relaxed),
            restored: self.restored.load(Ordering::Relaxed),
            skipped: self.skipped.load(Ordering::Relaxed),
            rows: self.rows.load(Ordering::Relaxed),
        }
    }
}

#[derive(Clone, Copy)]
struct MatrixJob<'a> {
    bytes: &'a [u8],
    output: &'a [AtomicU32],
}

impl<'a> MatrixJob<'a> {
    fn new(
        packed: &'a [u8],
        out: &'a mut [f32],
        rows: usize,
        cols: usize,
        n: usize,
        size: usize,
    ) -> Self {
        assert_eq!(out.len(), rows * n);
        assert_eq!(packed.len(), size * (rows / 4) * (cols / 32));
        const _: () = assert!(core::mem::align_of::<f32>() == core::mem::align_of::<AtomicU32>());
        // SAFETY: same size/alignment, all bits valid. Each exclusive borrow
        // outlives the blocking call. The two output ranges cannot overlap.
        let output =
            unsafe { core::slice::from_raw_parts(out.as_mut_ptr().cast::<AtomicU32>(), out.len()) };
        Self {
            bytes: packed,
            output,
        }
    }
}

struct Job<'a> {
    #[cfg_attr(not(target_arch = "x86_64"), allow(dead_code))]
    trial: Option<&'a Trial>,
    vectors: Option<&'a Vectors>,
    first: MatrixJob<'a>,
    second: Option<MatrixJob<'a>>,
    block: bool,
    inputs: &'a [Input],
    #[cfg_attr(not(target_arch = "x86_64"), allow(dead_code))]
    split: &'a [Input],
    #[cfg_attr(not(target_arch = "x86_64"), allow(dead_code))]
    leading: &'a [Leading],
    wide: &'a [Wide],
    bytesplit: bool,
    size: usize,
    rows: usize,
    groups: usize,
    next: AtomicUsize,
    finished: AtomicUsize,
}

impl Job<'_> {
    fn lanes(&self) -> usize {
        if self.trial.is_some_and(|t| t.port.zmm()) {
            16
        } else if self.block {
            8
        } else {
            4
        }
    }

    // Pad the first range to a whole work unit. No AP can straddle outputs
    // even if a test matrix ends on a partial 64-row unit. No barrier is
    // needed between two read-only visits to the same rounded input.
    fn chunk(&self) -> Option<(MatrixJob<'_>, usize, usize)> {
        self.chunk_at(self.next.fetch_add(64, Ordering::Relaxed))
    }

    fn chunk_at(&self, mut row: usize) -> Option<(MatrixJob<'_>, usize, usize)> {
        let matrix = if row < self.rows {
            self.first
        } else {
            let m = self.second?;
            row -= self.rows.next_multiple_of(64);
            if row >= self.rows {
                return None;
            }
            m
        };
        Some((matrix, row, (row + 64).min(self.rows)))
    }

    #[cfg(any(test, target_os = "uefi", feature = "host-gpu"))]
    fn complete(&self) -> bool {
        self.finished.load(Ordering::Acquire) == self.rows * (1 + self.second.is_some() as usize)
    }

    #[cfg(any(test, target_os = "uefi", nuc_gpu_lab))]
    fn restart(&self) {
        self.next.store(0, Ordering::Relaxed);
        self.finished.store(0, Ordering::Relaxed);
    }

    fn batch<const N: usize>(&self, row: usize, pos: usize, panel: &[u8], output: &[AtomicU32]) {
        let start = pos * self.groups;
        let input = &self.inputs[start..];
        let base = row % self.lanes();
        #[cfg(target_arch = "x86_64")]
        let values = if self.bytesplit {
            // SAFETY: only a positive SSSE3 check on the running processor
            // enables this path. Byte kernels run on the caller itself.
            unsafe {
                bytes::product::<N>(panel, self.size, input, self.groups, &self.wide[start..])
            }
        } else if self.lanes() == 16 {
            product::<N, false, 16>(panel, 4 * self.size, input, self.groups, &[], base)
        } else if self.block {
            product::<N, false, 8>(panel, 2 * self.size, input, self.groups, &[], base)
        } else if self.wide.is_empty() {
            product::<N, false, 4>(panel, self.size, input, self.groups, &[], 0)
        } else {
            product::<N, true, 4>(panel, self.size, input, self.groups, &self.wide[start..], 0)
        };
        #[cfg(not(target_arch = "x86_64"))]
        let values = {
            let _ = (self.wide, self.bytesplit);
            if self.block {
                let lanes = self.lanes();
                scalar::<N>(
                    panel,
                    (lanes / 4) * self.size,
                    input,
                    self.groups,
                    lanes,
                    base,
                )
            } else {
                scalar::<N>(panel, self.size, input, self.groups, 4, 0)
            }
        };
        for (i, a) in values.iter().enumerate() {
            let offset = (pos + i) * self.rows + row;
            for (d, x) in output[offset..offset + 4].iter().zip(a) {
                d.store(x.to_bits(), Ordering::Relaxed);
            }
        }
    }

    // Synchronous MP callback only. Its local fallback retains SSE2.
    fn dispatched(&self) {
        if let Some(v) = self.vectors {
            #[cfg(target_arch = "x86_64")]
            if !v.broken.load(Ordering::Acquire) && avx::run(self, v) {
                return;
            }
            v.skipped.fetch_add(1, Ordering::Relaxed);
        }
        self.worker();
    }

    fn worker(&self) {
        let n = self.inputs.len() / self.groups;
        let lanes = self.lanes();
        let width = self.size * self.groups * (lanes / 4);
        while let Some((m, start, end)) = self.chunk() {
            for row in (start..end).step_by(4) {
                let offset = row / lanes * width;
                let p = &m.bytes[offset..offset + width];
                let mut pos = 0;
                while pos + 4 <= n {
                    self.batch::<4>(row, pos, p, m.output);
                    pos += 4;
                }
                if pos + 2 <= n {
                    self.batch::<2>(row, pos, p, m.output);
                    pos += 2;
                }
                if pos < n {
                    self.batch::<1>(row, pos, p, m.output);
                }
            }
            self.finished.fetch_add(end - start, Ordering::Release);
        }
    }
}

pub(crate) fn byte_supported() -> bool {
    bytes::available()
}

pub(crate) struct Workers {
    #[cfg(target_os = "uefi")]
    pub profile: Option<RefCell<Profile>>,
    #[cfg(target_os = "uefi")]
    pub(crate) aux: crate::aux::Plan,
    pub trial: Option<Trial>,
    #[cfg(all(feature = "native-generate", target_os = "uefi"))]
    pub(crate) four: Option<crate::igpu::Four>,
    scratch: RefCell<Scratch>,
    byte_enabled: bool,
    vectors: Option<Vectors>,
    // Field order matters: stop and join the pool before closing MP Services.
    #[cfg(any(target_os = "uefi", nuc_gpu_lab))]
    pool: Option<pool::Pool>,
    #[cfg(all(feature = "host-gpu", not(target_os = "uefi")))]
    pub(crate) offload: Option<projection::Request>,
    #[cfg(nuc_gpu_lab)]
    pub(crate) gate: Option<RefCell<crate::swiglu::Trial>>,
    #[cfg(target_os = "uefi")]
    mp: Option<boot::ScopedProtocol<MpServices>>,
    pub calls: Cell<usize>,
    pub failures: Cell<usize>,
}

impl Workers {
    #[cfg(target_os = "uefi")]
    #[inline]
    pub(crate) fn aux_start(&self) -> Option<u64> {
        if !self.aux.enabled() || self.profile.is_none() {
            return None;
        }
        Some(unsafe { timestamp() })
    }
    #[cfg(target_os = "uefi")]
    #[inline]
    pub(crate) fn aux_end(&self, k: usize, start: Option<u64>) {
        if let (Some(start), Some(p)) = (start, &self.profile) {
            p.borrow_mut()
                .aux(k, unsafe { timestamp() }.wrapping_sub(start));
        }
    }
    #[cfg(target_os = "uefi")]
    pub(crate) fn gqa_end(&self, start: Option<u64>) {
        if let (Some(start), Some(p)) = (start, &self.profile) {
            let ticks = unsafe { timestamp() }.wrapping_sub(start);
            let ids = self
                .pool
                .as_ref()
                .and_then(|pool| pool.pair_ids())
                .unwrap_or_default();
            p.borrow_mut().gqa(ticks, ids, self.aux.gqa());
        }
    }

    #[cfg(target_os = "uefi")]
    pub(crate) fn fork_gqa(&self, ap: impl FnOnce() + Send, bsp: impl FnOnce()) -> bool {
        let (Some(pool), Some(sibling)) = (&self.pool, self.aux.gqa()) else {
            return false;
        };
        pool.pair(sibling, ap, bsp)
    }

    pub fn new(kernel: Kernel) -> Option<Self> {
        #[cfg(target_os = "uefi")]
        let mp = if kernel.parallel() {
            let h = boot::get_handle_for_protocol::<MpServices>().ok()?;
            let m = boot::open_protocol_exclusive::<MpServices>(h).ok()?;
            if m.get_number_of_processors().ok()?.enabled < 3 {
                return None;
            }
            Some(m)
        } else {
            None
        };
        #[cfg(not(target_os = "uefi"))]
        if (kernel.pool().is_some() && !cfg!(nuc_gpu_lab)) || (kernel.parallel() && !kernel.avx2())
        {
            return None;
        }
        Some(Self {
            trial: None,
            #[cfg(all(feature = "native-generate", target_os = "uefi"))]
            four: None,
            #[cfg(target_os = "uefi")]
            profile: None,
            #[cfg(target_os = "uefi")]
            aux: Default::default(),
            scratch: RefCell::new(Scratch::default()),
            byte_enabled: kernel.byte() && byte_supported(),
            vectors: kernel.avx2().then(Vectors::default),
            #[cfg(target_os = "uefi")]
            pool: match kernel.pool() {
                Some(n) => Some(pool::Pool::start(mp.as_ref()?, n).ok()?),
                None => None,
            },
            #[cfg(nuc_gpu_lab)]
            pool: match kernel.pool() {
                Some(n) => Some(pool::Pool::start(n)?),
                None => None,
            },
            #[cfg(all(feature = "host-gpu", not(target_os = "uefi")))]
            offload: None,
            #[cfg(nuc_gpu_lab)]
            gate: None,
            #[cfg(target_os = "uefi")]
            mp,
            calls: Cell::new(0),
            failures: Cell::new(0),
        })
    }

    pub fn pool_stats(&self) -> PoolStats {
        #[cfg(any(target_os = "uefi", nuc_gpu_lab))]
        if let Some(pool) = &self.pool {
            return pool.stats();
        }
        PoolStats::default()
    }

    pub fn vector_stats(&self) -> VectorStats {
        #[cfg(any(target_os = "uefi", nuc_gpu_lab))]
        if let Some(pool) = &self.pool {
            return pool.vectors();
        }
        self.vectors
            .as_ref()
            .map(Vectors::snapshot)
            .unwrap_or_default()
    }

    #[cfg(all(feature = "native-generate", target_os = "uefi"))]
    pub(crate) fn split_head(
        &self,
        packed: &[u8],
        inputs: &[Input],
        scores: &mut [f32],
        prefix: usize,
        gpu: impl FnOnce() -> Result<(), &'static str>,
    ) -> Result<(), &'static str> {
        let pool = self.pool.as_ref().ok_or("four-no-pool")?;
        let trial = self
            .trial
            .as_ref()
            .filter(|t| t.port == Port::Zswap && !t.shadow)
            .ok_or("four-port")?;
        let job = Job {
            trial: Some(trial),
            vectors: self.vectors.as_ref(),
            first: MatrixJob::new(packed, scores, eu_head::ROWS, eu_head::COLS, 4, 80),
            second: None,
            block: true,
            inputs,
            split: &[],
            leading: &[],
            wide: &[],
            bytesplit: false,
            size: 80,
            rows: eu_head::ROWS,
            groups: eu_head::COLS / 32,
            next: 0.into(),
            finished: 0.into(),
        };
        self.calls.set(self.calls.get() + 1);
        pool.alongside(&job, prefix, gpu)
    }

    fn run(&self, job: &Job<'_>) {
        #[cfg(any(target_os = "uefi", nuc_gpu_lab))]
        if let Some(pool) = &self.pool {
            if self.failures.get() == 0 {
                self.calls.set(self.calls.get() + 1);
                if pool.run(job) {
                    return;
                }
                self.failures.set(1);
                job.restart();
            }
            // Complete initialized output for the current forward pass. The
            // engine rejects this request before emitting the next token.
            return job.worker();
        }
        #[cfg(target_os = "uefi")]
        // A timeout can cost 30 seconds. After the first failure, finish
        // this request locally instead of retrying at every matrix.
        if let Some(mp) = self.mp.as_ref().filter(|_| self.failures.get() == 0) {
            use core::{ffi::c_void, time::Duration};
            extern "efiapi" fn worker(arg: *mut c_void) {
                // SAFETY: only this blocking dispatch calls the procedure.
                // The APs read immutable inputs, write atomics and never call EFI.
                unsafe { &*arg.cast::<Job<'_>>() }.dispatched();
            }
            self.calls.set(self.calls.get() + 1);
            let arg = core::ptr::from_ref(job).cast_mut().cast();
            let ok = mp
                .startup_all_aps(false, worker, arg, None, Some(Duration::from_secs(30)))
                .is_ok();
            if ok && job.complete() {
                return;
            }
            // Even on timeout, blocking MP Services stops the APs before
            // returning. Do not publish a partial output or silently count it.
            self.failures.set(self.failures.get() + 1);
            job.restart();
        }
        #[cfg(target_os = "uefi")]
        job.worker();
        #[cfg(not(target_os = "uefi"))]
        job.dispatched();
    }
}

#[derive(Default)]
struct Scratch {
    inputs: Vec<Input>,
    split: Vec<Input>,
    leading: Vec<Leading>,
    wide: Vec<Wide>,
}

impl Scratch {
    fn prepare(&mut self, x: &[f32], kernel: Kernel, bytesplit: bool) {
        self.inputs.clear();
        let convert: fn(&[f32]) -> Input = Input::new;
        #[cfg(target_arch = "x86_64")]
        let convert = if kernel.block() {
            Input::simultaneous
        } else {
            convert
        };
        self.inputs.extend(x.chunks_exact(32).map(convert));
        self.wide.clear();
        if kernel.wide() {
            if bytesplit {
                self.wide.extend(self.inputs.iter().map(bytes::broadcast));
            } else {
                self.wide
                    .extend(self.inputs.iter().map(|a| Wide(a.pairs.map(|p| [p; 4]))));
            }
        }
    }
}

// Each request owns its scratch. gate and up can consume the very same
// rounded inputs without making guesses about pointer identity or lifetimes.
pub(crate) fn apply(
    format: Format,
    packed: &[u8],
    rows: usize,
    cols: usize,
    x: &[f32],
    out: &mut [f32],
    workers: Option<&Workers>,
    kernel: Kernel,
    up: Option<(&[u8], &mut [f32])>,
) {
    #[cfg(target_os = "uefi")]
    let timing = workers
        .and_then(|w| w.profile.as_ref())
        .map(|p| (p, unsafe { timestamp() }, up.is_some()));
    let mut local = Scratch::default();
    let mut retained = workers
        .filter(|_| kernel.shared_ffn())
        .map(|w| w.scratch.borrow_mut());
    let temp = retained.as_deref_mut().unwrap_or(&mut local);
    let bytesplit = kernel.byte() && workers.map_or_else(byte_supported, |w| w.byte_enabled);
    let trial = workers.and_then(|w| w.trial.as_ref());
    let n = x.len() / cols;
    #[cfg(target_os = "uefi")]
    let custom = workers.filter(|w| w.aux.enabled() && n <= 4 && kernel.block() && !kernel.wide());
    #[cfg(target_os = "uefi")]
    if let Some(w) = custom {
        let start = w.aux_start();
        if w.aux.input() {
            let check = trial.is_some_and(|t| t.shadow);
            let Some((n_guards, skipped)) = auxiliary::convert(&mut temp.inputs, x, check) else {
                w.failures.set(1);
                return;
            };
            if let Some(p) = &w.profile {
                p.borrow_mut()
                    .converted(temp.inputs.len(), n_guards, skipped);
            }
            temp.wide.clear();
        } else {
            temp.prepare(x, kernel, bytesplit);
        }
        w.aux_end(1, start);
    } else {
        temp.prepare(x, kernel, bytesplit);
    }
    #[cfg(not(target_os = "uefi"))]
    temp.prepare(x, kernel, bytesplit);
    temp.leading.clear();
    if trial.is_some_and(|t| t.port == Port::Ztable) {
        Leading::prepare(&mut temp.leading, &temp.inputs, cols / 32);
    }
    temp.split.clear();
    let separate = match trial.map(|t| t.port) {
        Some(Port::Split) => temp.inputs.len(),
        Some(p) if p.byte_dot() => temp.inputs.len(),
        // AVX2 rows() always consumes 4+2 first. Only the final position
        // (if present) needs a copy of the two separate input byte planes.
        Some(Port::SplitOne) if n % 2 == 1 => cols / 32,
        _ => 0,
    };
    if separate > 0 {
        temp.split
            .extend(temp.inputs[temp.inputs.len() - separate..].iter().map(
                if trial.is_some_and(|t| t.port.byte_dot()) {
                    bytes::planes
                } else {
                    bytes::separate
                },
            ));
    }
    #[cfg(all(feature = "host-gpu", not(target_os = "uefi")))]
    if format == Format::QW41Coder3
        && rows == projection::ROWS
        && cols == projection::COLS
        && up.is_none()
    {
        if let Some(w) = workers.filter(|w| w.offload.as_ref().is_some_and(|r| r.head.is_some())) {
            projection::accelerate(w, &temp.inputs, packed, out);
            return;
        }
    }
    let size = stride(format);
    let run = |first: MatrixJob<'_>, second: Option<MatrixJob<'_>>| {
        let job = Job {
            trial,
            vectors: workers.and_then(|w| w.vectors.as_ref()),
            first,
            second,
            block: kernel.block(),
            inputs: &temp.inputs,
            split: &temp.split,
            leading: &temp.leading,
            wide: &temp.wide,
            bytesplit,
            size,
            rows,
            groups: cols / 32,
            next: AtomicUsize::new(0),
            finished: AtomicUsize::new(0),
        };
        if let Some(w) = workers {
            w.run(&job);
        } else {
            job.worker();
        }
    };
    #[cfg(all(feature = "host-gpu", not(target_os = "uefi")))]
    if format == Format::QW41Coder3
        && n == 16
        && rows == projection::FFN
        && cols == projection::COLS
        && up.is_some()
    {
        if let Some(w) = workers {
            if let Some(device) = w.offload.as_ref().and_then(|r| r.gates.as_ref()) {
                let (bytes, target) = up.unwrap();
                let mut done = false;
                let result = device.gate(
                    packed,
                    projection::as_bytes(&temp.inputs),
                    out,
                    &mut || {
                        run(MatrixJob::new(bytes, target, rows, cols, n, size), None);
                        done = true;
                    },
                    &mut |dst| run(MatrixJob::new(packed, dst, rows, cols, n, size), None),
                );
                if !done || result.is_err() {
                    eprintln!("OFFLOAD_ERROR gate {result:?}");
                    out.fill(f32::NAN);
                    w.failures.set(1);
                }
                return;
            }
        }
    }
    #[cfg(all(feature = "native-generate", target_os = "uefi"))]
    if format == Format::QW41Coder3
        && rows == eu_head::ROWS
        && cols == eu_head::COLS
        && up.is_none()
    {
        if let Some((w, device)) = workers.and_then(|w| Some((w, w.four.as_ref()?))) {
            if n == eu_head::POSITIONS {
                device.project(w, packed, &temp.inputs, out, |dst| {
                    run(MatrixJob::new(packed, dst, rows, cols, n, size), None)
                });
                return;
            }
        }
    }
    let first = MatrixJob::new(packed, out, rows, cols, n, size);
    let second = up.map(|(bytes, target)| MatrixJob::new(bytes, target, rows, cols, n, size));
    if kernel.fused() {
        run(first, second);
    } else {
        run(first, None);
        if let Some(other) = second {
            run(other, None);
        }
    }
    #[cfg(target_os = "uefi")]
    if let Some((profile, start, pair)) = timing {
        let elapsed = unsafe { timestamp() }.wrapping_sub(start);
        profile.borrow_mut().add(n, rows, cols, pair, elapsed);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{accel::Matrix, model::Options, BATCH};

    #[test]
    fn activations_include_both_signs_and_zero() {
        let mut src = [0f32; 32];
        let zero = Input::new(&src);
        assert_eq!(zero.pairs, [0; 16]);
        assert_eq!(zero.correction, 0);
        src[0] = 1.;
        src[1] = -1.;
        src[2] = 0.5;
        src[3] = -0.5;
        let a = Input::new(&src);
        assert_eq!(a.pairs[0] as u32, 0x80017fff);
        assert_eq!(a.pairs[1] as u32, 0xc0004000);
        assert_eq!(a.correction, 0);
    }

    #[test]
    #[cfg(target_arch = "x86_64")]
    fn simultaneous_rounding_matches_scalar() {
        for scale in [
            0.,
            f32::from_bits(1),
            f32::MIN_POSITIVE,
            0.2,
            1.,
            3.87,
            32767.,
            1e20,
            f32::MAX,
        ] {
            for seed in 0..48 {
                let mut src = core::array::from_fn::<f32, 32, _>(|i| {
                    (((i * 89 + seed * 227) % 65535) as f32 - 32767.) / 32767. * scale
                });
                src[seed % 32] = scale;
                src[(seed + 1) % 32] = -scale;
                src[(seed + 2) % 32] = -0.;
                src[(seed + 3) % 32] = 0.5 * scale;
                if seed > 36 {
                    src[seed - 37] = f32::NAN;
                }
                let a = Input::new(&src);
                let b = Input::simultaneous(&src);
                assert_eq!(a.pairs, b.pairs);
                assert_eq!(a.correction, b.correction);
                assert_eq!(a.factor.to_bits(), b.factor.to_bits());
            }
        }
    }

    #[test]
    fn panels_match_unpacked_columns_and_scalar_products() {
        const R: usize = 144;
        const C: usize = 128;
        for format in Format::ALL {
            let mut src: Vec<u8> = (0..R * C / 2)
                .map(|i| (i * 97 + i / 7 + i / 121) as u8)
                .collect();
            for i in 0..R * C / 32 {
                let scale = ((i * 11 % 173) as f32 - 93.) / 631.11;
                src.extend_from_slice(&scale.to_le_bytes()[4 - format.scale_size()..]);
            }
            let mut packed = vec![0x9d; src.len()];
            pack(format, &src, R, C, &mut packed);
            let mut block = vec![0x3e; src.len()];
            pack_rows::<8>(format, &src, R, C, &mut block);
            let mut packed16 = vec![0x4d; src.len()];
            pack_rows::<16>(format, &src, R, C, &mut packed16);
            let matrix = Matrix::read_as(
                &mut &src[..],
                R,
                C,
                Options {
                    format,
                    kernel: Kernel::Scalar,
                },
            );
            let fast = Matrix::read_as(
                &mut &packed[..],
                R,
                C,
                Options {
                    format,
                    kernel: Kernel::Pi,
                },
            );
            for row in 0..R {
                let (mut a, mut b) = ([0f32; C], [0f32; C]);
                matrix.extract(row, &mut a);
                fast.extract(row, &mut b);
                assert_eq!(a.map(f32::to_bits), b.map(f32::to_bits));
                extract(format, &block, row, &mut b, 8);
                assert_eq!(a.map(f32::to_bits), b.map(f32::to_bits));
                extract(format, &packed16, row, &mut b, 16);
                assert_eq!(a.map(f32::to_bits), b.map(f32::to_bits));
            }
            for n in [1, 2, 3, 4, 5, 7, BATCH] {
                let x: Vec<f32> = (0..n * C)
                    .map(|i| {
                        if i < 32 {
                            0.
                        } else {
                            ((i * 149 % 241) as f32 - 117.) / 91.6
                        }
                    })
                    .collect();
                let mut out = vec![f32::NAN; R * n];
                fast.apply(&x, &mut out);
                let mut expanded = vec![f32::NAN; R * n];
                for kind in [
                    Kernel::PiWide,
                    Kernel::PiByte,
                    Kernel::PiWideFfn,
                    Kernel::PiByteFfn,
                    Kernel::PiAvx2Mp,
                    Kernel::PiTrioAvx2Mp,
                    Kernel::PiFusedAvx2Mp,
                    Kernel::PiBlockAvx2Mp,
                ] {
                    let packed = if kind.block() { &block } else { &packed };
                    let worker = Workers::new(kind).unwrap();
                    let mut again = vec![f32::NAN; R * n];
                    apply(
                        format,
                        &packed,
                        R,
                        C,
                        &x,
                        &mut expanded,
                        Some(&worker),
                        kind,
                        Some((&packed, &mut again)),
                    );
                    for values in [&expanded, &again] {
                        assert!(
                            values
                                .iter()
                                .zip(&out)
                                .all(|(a, b)| a.to_bits() == b.to_bits()),
                            "{format:?} {kind:?} n={n}"
                        );
                    }
                }
                if format == Format::QW41Coder3 {
                    let kernel = Kernel::PiBlockGuideAvx2Mp;
                    for port in [Port::Zword, Port::Zbyte] {
                        let mut worker = Workers::new(kernel).unwrap();
                        worker.trial = Some(Trial::new(port, false));
                        let mut again = vec![f32::NAN; R * n];
                        apply(
                            format,
                            &packed16,
                            R,
                            C,
                            &x,
                            &mut expanded,
                            Some(&worker),
                            kernel,
                            Some((&packed16, &mut again)),
                        );
                        for values in [&expanded, &again] {
                            assert!(
                                values
                                    .iter()
                                    .zip(&out)
                                    .all(|(a, b)| a.to_bits() == b.to_bits()),
                                "{port:?} n={n}"
                            );
                        }
                    }
                }
                let inputs: Vec<Input> = x.chunks_exact(32).map(Input::new).collect();
                for row in (0..R).step_by(4) {
                    let size = stride(format);
                    let width = size * C / 32;
                    let p = &packed[row / 4 * width..][..width];
                    for (k, input) in inputs.chunks_exact(C / 32).enumerate() {
                        let want = scalar::<1>(p, size, input, C / 32, 4, 0);
                        for lane in 0..4 {
                            assert_eq!(
                                out[k * R + row + lane].to_bits(),
                                want[0][lane].to_bits(),
                                "{format:?}, row={row} lane={lane} pos={k}/{n}"
                            );
                        }
                    }
                }
                let mut concurrent = Vec::new();
                concurrent.extend((0..n * R).map(|_| AtomicU32::new(f32::NAN.to_bits())));
                let other: Vec<_> = (0..n * R).map(|_| AtomicU32::new(0)).collect();
                let mut rotated = packed.clone();
                rotated.rotate_left(4 * stride(format));
                let job = Job {
                    trial: None,
                    vectors: None,
                    first: MatrixJob {
                        bytes: &packed,
                        output: &concurrent,
                    },
                    second: Some(MatrixJob {
                        bytes: &rotated,
                        output: &other,
                    }),
                    block: false,
                    inputs: &inputs,
                    split: &[],
                    leading: &[],
                    wide: &[],
                    bytesplit: false,
                    size: stride(format),
                    rows: R,
                    groups: C / 32,
                    next: AtomicUsize::new(0),
                    finished: AtomicUsize::new(0),
                };
                std::thread::scope(|s| {
                    s.spawn(|| job.worker());
                    job.worker();
                });
                for pass in 0..2 {
                    assert!(job.complete());
                    for (i, (x, y)) in concurrent.iter().zip(&out).enumerate() {
                        assert_eq!(x.load(Ordering::Relaxed), y.to_bits());
                        let want = out[i / R * R + (i + 4) % R];
                        assert_eq!(other[i].load(Ordering::Relaxed), want.to_bits());
                    }
                    if pass == 0 {
                        // Simulate a timeout. Retry both matrices from row zero.
                        other[0].store(f32::NAN.to_bits(), Ordering::Relaxed);
                        job.restart();
                        assert!(!job.complete());
                        job.worker();
                    }
                }
            }
        }
    }
}

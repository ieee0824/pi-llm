//! Pi-style group-local storage in a scratch image. Codes stay at 4 bits.
//! Each 4x32 panel has four 16-byte vectors followed by four multipliers.
//! For each row, two u16 lanes contain the even and odd columns of 8 codes.
use crate::model::{Format, Kernel};
use alloc::vec::Vec;
use core::cell::{Cell, RefCell};
#[cfg(target_arch = "x86_64")]
mod avx;
mod bytes;
use core::sync::atomic::{AtomicU32, AtomicUsize, Ordering};
#[cfg(target_os = "uefi")]
use uefi::{boot, proto::pi::mp::MpServices};

fn stride(f: Format) -> usize {
    64 + 4 * f.scale_size()
}

pub fn prepare(format: Format, src: &[u8], dst: &mut [u8]) -> Result<(), &'static str> {
    if dst.len() != format.size() {
        return Err("panel size");
    }
    let mut copied = 0;
    format.walk(src, |offset, rows, cols, matrix| {
        dst[copied..offset].copy_from_slice(&src[copied..offset]);
        copied = offset + matrix.len();
        pack(format, matrix, rows, cols, &mut dst[offset..copied]);
    })?;
    dst[copied..].copy_from_slice(&src[copied..]);
    Ok(())
}

pub(crate) fn pack(format: Format, src: &[u8], rows: usize, cols: usize, dst: &mut [u8]) {
    let width = format.scale_size();
    let groups = cols / 32;
    let (codes, scales) = src.split_at(rows * cols / 2);
    for (i, panel) in dst.chunks_exact_mut(stride(format)).enumerate() {
        let row = i / groups * 4;
        let group = i % groups;
        let head = row / 16 * cols * 8 + group * 256 + row % 16 * 4;
        for lane in 0..4 {
            for octet in 0..4 {
                let p = head + octet * 64 + lane * 4;
                let q = &codes[p..p + 4];
                let o = octet * 16 + lane * 4;
                for j in 0..2 {
                    panel[o + 2 * j] = (q[j] & 15) | (q[j + 2] << 4);
                    panel[o + 2 * j + 1] = (q[j] >> 4) | (q[j + 2] & 0xf0);
                }
            }
            let p = ((row + lane) * groups + group) * width;
            let o = 64 + lane * width;
            panel[o..o + width].copy_from_slice(&scales[p..p + width]);
        }
    }
}

fn scale(panel: &[u8], lane: usize) -> f32 {
    let b = &panel[64..];
    if b.len() == 16 {
        f32::from_le_bytes(b[4 * lane..4 * lane + 4].try_into().unwrap())
    } else {
        f32::from_bits(
            u32::from(u16::from_le_bytes(
                b[2 * lane..2 * lane + 2].try_into().unwrap(),
            )) << 16,
        )
    }
}

fn code(panel: &[u8], lane: usize, c: usize) -> i32 {
    let pos = c / 8 * 16 + lane * 4 + c % 2 * 2 + c % 8 / 4;
    ((panel[pos] >> (c % 4 / 2 * 4)) & 15) as i32
}

pub fn extract(format: Format, packed: &[u8], row: usize, dst: &mut [f32]) {
    let size = stride(format);
    let start = row / 4 * (dst.len() / 32) * size;
    let lane = row % 4;
    for (d, panel) in dst
        .chunks_exact_mut(32)
        .zip(packed[start..].chunks_exact(size))
    {
        let factor = scale(panel, lane);
        for (c, v) in d.iter_mut().enumerate() {
            *v = (code(panel, lane, c) - 8) as f32 * factor;
        }
    }
}

// Per input group, broadcast a pair of signed activations to four rows.
// Using unsigned weight codes avoids a subtraction for every unpacked value.
// Even 32*15*32767 fits in i32. Correct the zero point before conversion.
struct Input {
    pairs: [i32; 16],
    correction: i32,
    factor: f32,
}

impl Input {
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
) -> [[f32; 4]; N] {
    let mut out = [[0.; 4]; N];
    for (g, panel) in panels.chunks_exact(size).enumerate() {
        for k in 0..N {
            let x = &input[k * groups + g];
            for lane in 0..4 {
                let mut sum = 0i32;
                for c in 0..32 {
                    let a = (x.pairs[c / 2] >> (c % 2 * 16)) as i16 as i32;
                    sum += (code(panel, lane, c) - 8) * a;
                }
                out[k][lane] += (sum as f32 * x.factor) * scale(panel, lane);
            }
        }
    }
    out
}

// Reuse 16 pre-broadcast pairs for each four rows of every input group.
#[repr(align(16))]
struct Wide([[i32; 4]; 16]);

#[cfg(target_arch = "x86_64")]
#[inline(always)]
fn product<const N: usize, const WIDE: bool>(
    panels: &[u8],
    size: usize,
    input: &[Input],
    groups: usize,
    wide: &[Wide],
) -> [[f32; 4]; N] {
    use core::arch::x86_64::*;
    assert!(size == 72 || size == 80);
    assert!(input.len() >= groups * N && panels.len() == groups * size);
    assert!(!WIDE || wide.len() >= groups * N);
    // SAFETY: SSE2 is part of the x64 target. All loads are unaligned and
    // contained in each checked 72- or 80-byte panel, all stores in out.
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
                let bits = _mm_loadu_si128(p.as_ptr().add(i * 16).cast());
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
            let ptr = p.as_ptr().add(64);
            let scales = if size == 80 {
                _mm_loadu_ps(ptr.cast())
            } else {
                let b = _mm_loadl_epi64(ptr.cast());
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

struct Job<'a> {
    vectors: Option<&'a Vectors>,
    bytes: &'a [u8],
    inputs: &'a [Input],
    wide: &'a [Wide],
    bytesplit: bool,
    output: &'a [AtomicU32],
    size: usize,
    rows: usize,
    groups: usize,
    next: AtomicUsize,
    finished: AtomicUsize,
}

impl Job<'_> {
    fn batch<const N: usize>(&self, row: usize, pos: usize, panel: &[u8]) {
        let start = pos * self.groups;
        let input = &self.inputs[start..];
        #[cfg(target_arch = "x86_64")]
        let values = if self.bytesplit {
            // SAFETY: only a positive SSSE3 check on the running processor
            // enables this path. Byte kernels run on the caller itself.
            unsafe {
                bytes::product::<N>(panel, self.size, input, self.groups, &self.wide[start..])
            }
        } else if self.wide.is_empty() {
            product::<N, false>(panel, self.size, input, self.groups, &[])
        } else {
            product::<N, true>(panel, self.size, input, self.groups, &self.wide[start..])
        };
        #[cfg(not(target_arch = "x86_64"))]
        let values = {
            let _ = (self.wide, self.bytesplit);
            scalar::<N>(panel, self.size, input, self.groups)
        };
        for (i, a) in values.iter().enumerate() {
            let offset = (pos + i) * self.rows + row;
            for (d, x) in self.output[offset..offset + 4].iter().zip(a) {
                d.store(x.to_bits(), Ordering::Relaxed);
            }
        }
    }

    // Only the AP calls this in the guest. In particular the fallback
    // path on the BSP never changes any control or extended registers.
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
        let width = self.size * self.groups;
        loop {
            let start = self.next.fetch_add(64, Ordering::Relaxed);
            if start >= self.rows {
                break;
            }
            let end = (start + 64).min(self.rows);
            for row in (start..end).step_by(4) {
                let offset = row / 4 * width;
                let p = &self.bytes[offset..offset + width];
                let mut pos = 0;
                while pos + 4 <= n {
                    self.batch::<4>(row, pos, p);
                    pos += 4;
                }
                if pos + 2 <= n {
                    self.batch::<2>(row, pos, p);
                    pos += 2;
                }
                if pos < n {
                    self.batch::<1>(row, pos, p);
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
    scratch: RefCell<Scratch>,
    byte_enabled: bool,
    vectors: Option<Vectors>,
    #[cfg(target_os = "uefi")]
    mp: Option<boot::ScopedProtocol<MpServices>>,
    pub calls: Cell<usize>,
    pub failures: Cell<usize>,
}

impl Workers {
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
        if kernel.parallel() && !kernel.avx2() {
            return None;
        }
        Some(Self {
            scratch: RefCell::new(Scratch::default()),
            byte_enabled: kernel.byte() && byte_supported(),
            vectors: kernel.avx2().then(Vectors::default),
            #[cfg(target_os = "uefi")]
            mp,
            calls: Cell::new(0),
            failures: Cell::new(0),
        })
    }

    pub fn vector_stats(&self) -> VectorStats {
        self.vectors
            .as_ref()
            .map(Vectors::snapshot)
            .unwrap_or_default()
    }

    fn run(&self, job: &Job<'_>) {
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
            if ok && job.finished.load(Ordering::Acquire) == job.rows {
                return;
            }
            // Even on timeout, blocking MP Services stops the APs before
            // returning. Do not publish a partial output or silently count it.
            self.failures.set(self.failures.get() + 1);
            job.next.store(0, Ordering::Relaxed);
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
    wide: Vec<Wide>,
}

impl Scratch {
    fn prepare(&mut self, x: &[f32], kernel: Kernel, bytesplit: bool) {
        self.inputs.clear();
        self.inputs.extend(x.chunks_exact(32).map(Input::new));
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
    let mut local = Scratch::default();
    let mut retained = workers
        .filter(|_| kernel.shared_ffn())
        .map(|w| w.scratch.borrow_mut());
    let temp = retained.as_deref_mut().unwrap_or(&mut local);
    let bytesplit = kernel.byte() && workers.map_or_else(byte_supported, |w| w.byte_enabled);
    temp.prepare(x, kernel, bytesplit);
    let run = |packed: &[u8], out: &mut [f32]| {
        assert_eq!(out.len(), rows * (x.len() / cols));
        let size = stride(format);
        assert_eq!(packed.len(), size * (rows / 4) * (cols / 32));
        const _: () = assert!(core::mem::align_of::<f32>() == core::mem::align_of::<AtomicU32>());
        // SAFETY: same size/alignment, every bit pattern is valid. This exclusive
        // borrow is not accessed as floats again until the blocking job is over.
        let output =
            unsafe { core::slice::from_raw_parts(out.as_mut_ptr().cast::<AtomicU32>(), out.len()) };
        let job = Job {
            vectors: workers.and_then(|w| w.vectors.as_ref()),
            bytes: packed,
            inputs: &temp.inputs,
            wide: &temp.wide,
            bytesplit,
            output,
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
    run(packed, out);
    if let Some((bytes, target)) = up {
        run(bytes, target)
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
    fn panels_match_unpacked_columns_and_scalar_products() {
        const R: usize = 144;
        const C: usize = 128;
        for format in [Format::QW41, Format::QW4B] {
            let mut src: Vec<u8> = (0..R * C / 2)
                .map(|i| (i * 97 + i / 7 + i / 121) as u8)
                .collect();
            for i in 0..R * C / 32 {
                let scale = ((i * 11 % 173) as f32 - 93.) / 631.11;
                src.extend_from_slice(&scale.to_le_bytes()[4 - format.scale_size()..]);
            }
            let mut packed = vec![0x9d; src.len()];
            pack(format, &src, R, C, &mut packed);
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
                ] {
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
                let inputs: Vec<Input> = x.chunks_exact(32).map(Input::new).collect();
                for row in (0..R).step_by(4) {
                    let size = stride(format);
                    let width = size * C / 32;
                    let p = &packed[row / 4 * width..][..width];
                    for (k, input) in inputs.chunks_exact(C / 32).enumerate() {
                        let want = scalar::<1>(p, size, input, C / 32);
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
                let job = Job {
                    vectors: None,
                    bytes: &packed,
                    inputs: &inputs,
                    wide: &[],
                    bytesplit: false,
                    output: &concurrent,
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
                assert_eq!(job.finished.load(Ordering::Acquire), R);
                for (x, y) in concurrent.iter().zip(out) {
                    assert_eq!(x.load(Ordering::Relaxed), y.to_bits());
                }
            }
        }
    }
}

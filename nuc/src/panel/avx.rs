//! Combine two four-row panels or use a contiguous eight-row panel.
//! All instructions needing YMM are confined to the target-feature functions.
use super::{Input, Job, MatrixJob, Port, Vectors};
mod ports;
mod vnni;

/// SAFETY: a wide guard must cover this entire call. The generated entry
/// performs unaligned memory operations on the validated complete panel.
pub(super) unsafe fn tiny(src: &[u8], inputs: &[Input], dst: &mut [f32]) {
    assert_eq!(src.len(), inputs.len() * 320);
    assert!(!inputs.is_empty() && dst.len() == 16);
    unsafe {
        vnni::single_panel(
            src.as_ptr(),
            inputs.as_ptr(),
            inputs.len(),
            dst.as_mut_ptr(),
        );
    }
}
use core::arch::x86_64::*;
use core::sync::atomic::Ordering;

#[cfg(target_os = "uefi")]
mod state;
#[cfg(any(target_os = "uefi", test))]
mod xstate;

#[cfg(target_os = "uefi")]
pub(super) fn status() -> Result<[u64; 8], &'static str> {
    state::status(hardware(false))
}

fn hardware(extended: bool) -> u32 {
    detect(extended).0
}

fn detect(extended: bool) -> (u32, bool) {
    const REQUIRED: u32 = (1 << 26) | (1 << 28); // XSAVE, AVX
    if __cpuid(0).eax < 0xd || __cpuid(1).ecx & REQUIRED != REQUIRED {
        return (0, false);
    }
    let f = __cpuid_count(7, 0);
    if f.ebx & (1 << 5) == 0 || (extended && !vnni::features(f.ebx, f.ecx)) {
        return (0, false);
    }
    let supported = __cpuid_count(0xd, 0).eax;
    let required = if extended { 0xe7 } else { 7 };
    if supported & required == required {
        (supported, f.ecx & (1 << 1) != 0)
    } else {
        (0, false)
    }
}

#[cfg(target_os = "uefi")]
pub(super) fn vbmi_supported() -> bool {
    detect(true).1
}

// Per-BSP pool or AP callback, never in Shared.
#[derive(Default)]
pub(super) struct Local {
    #[cfg(target_os = "uefi")]
    wide: core::cell::OnceCell<LocalWide>,
}

#[cfg(target_os = "uefi")]
struct LocalWide {
    supported: u32,
    vbmi: bool,
    layout: xstate::Layout,
}

#[cfg(target_os = "uefi")]
impl LocalWide {
    fn read() -> Self {
        let (supported, vbmi) = detect(true);
        let layout = xstate::Layout::read(|n| {
            if supported == 0 {
                return (0, 0, 0);
            }
            let p = __cpuid_count(0xd, n);
            (p.eax, p.ebx, p.ecx)
        });
        Self {
            supported,
            vbmi,
            layout,
        }
    }
}

// EVEX.256 uses the AVX-512 register file as well. Do not substitute the
// later VEX AVX-VNNI extension, which Tiger Lake does not require here.
pub(super) fn vnni_supported() -> bool {
    hardware(true) != 0
}

#[cfg(not(target_os = "uefi"))]
pub(super) fn available() -> bool {
    // SAFETY: the host OS must already have enabled XSAVE and YMM state.
    hardware(false) != 0 && __cpuid(1).ecx & (1 << 27) != 0 && unsafe { _xgetbv(0) & 7 == 7 }
}

pub(crate) fn wide_available() -> bool {
    #[cfg(target_os = "uefi")]
    {
        vnni_supported()
    }
    #[cfg(not(target_os = "uefi"))]
    {
        // SAFETY: available checks OSXSAVE before XGETBV.
        available() && vnni_supported() && unsafe { _xgetbv(0) } & 0xe7 == 0xe7
    }
}

/// Only run bounded arithmetic with the full, verified register file.
pub(crate) fn with_wide_state(run: impl FnOnce()) -> bool {
    #[cfg(target_os = "uefi")]
    {
        state::wide_guard(run)
    }
    #[cfg(not(target_os = "uefi"))]
    {
        if !wide_available() {
            return false;
        }
        run();
        true
    }
}

pub(super) fn run(job: &Job<'_>, counts: &Vectors) -> bool {
    part(job, counts, None, usize::MAX)
}

// A pool lane owns its reserved first chunk. The BSP limits work per
// interrupt-masked invocation and rejoins the dynamic queue between calls.
pub(super) fn part(job: &Job<'_>, counts: &Vectors, first: Option<usize>, limit: usize) -> bool {
    part_local(job, counts, first, limit, &Local::default())
}

pub(super) fn part_local(
    job: &Job<'_>,
    counts: &Vectors,
    first: Option<usize>,
    limit: usize,
    _local: &Local,
) -> bool {
    if job.rows % 8 != 0 || job.bytesplit {
        return false;
    }
    let port = job.trial.map_or(Port::Stock, |t| t.port);
    let extended = port.vnni();
    if extended && (!job.block || job.size != 80 || job.rows % job.lanes() != 0) {
        return false;
    }
    #[cfg(target_os = "uefi")]
    {
        let (supported, vbmi, layout) = if port.local() {
            let caps = _local.wide.get_or_init(LocalWide::read);
            (caps.supported, caps.vbmi, Some(&caps.layout))
        } else {
            let (mask, vbmi) = detect(extended);
            (mask, vbmi, None)
        };
        if supported == 0 || (port.vbmi() && !vbmi) {
            return false;
        }
        // SAFETY: the current CPU passed the feature checks. This region
        // does no allocation, firmware calls, or waiting on other CPUs.
        unsafe { state::execute(job, counts, first, limit, supported, layout) }
    }
    #[cfg(not(target_os = "uefi"))]
    {
        if !available()
            || (port.vbmi() && !detect(true).1)
            || (extended && (!vnni_supported() || unsafe { _xgetbv(0) } & 0xe7 != 0xe7))
        {
            return false;
        }
        // SAFETY: the OS manages vector state on this host.
        let rows = unsafe { worker(job, first, limit) };
        counts.entered.fetch_add(1, Ordering::Relaxed);
        counts.restored.fetch_add(1, Ordering::Relaxed);
        counts.rows.fetch_add(rows, Ordering::Relaxed);
        true
    }
}

#[target_feature(enable = "avx2")]
#[inline]
unsafe fn batch<const N: usize, const BLOCK: bool>(
    job: &Job<'_>,
    m: MatrixJob<'_>,
    row: usize,
    pos: usize,
    panels: &[u8],
) {
    let groups = job.groups;
    let size = job.size;
    let input: &[Input] = &job.inputs[pos * groups..][..N * groups];
    if let Some(trial) = job.trial.filter(|t| t.port != Port::Stock) {
        assert!(BLOCK);
        let source = match trial.port {
            Port::Split => &job.split[pos * groups..][..N * groups],
            Port::SplitOne if N == 1 => {
                debug_assert_eq!((pos + 1) * groups, job.inputs.len());
                &job.split[job.split.len() - groups..]
            }
            _ => input,
        };
        // SAFETY: same per-CPU guard as the reference loop below.
        let result = unsafe { ports::compute::<N>(trial.port, panels, source, groups) };
        for (k, values) in result.iter().enumerate() {
            let start = (pos + k) * job.rows + row;
            for (d, x) in m.output[start..start + 8].iter().zip(values) {
                d.store(x.to_bits(), Ordering::Relaxed);
            }
        }
        return;
    }
    assert!(size == 72 || size == 80);
    let width = groups * size;
    assert_eq!(panels.len(), 2 * width);
    let mask = _mm256_set1_epi16(15);
    let mut acc = [_mm256_setzero_ps(); N];
    for g in 0..groups {
        let mut sum = [_mm256_setzero_si256(); N];
        for k in 0..N {
            sum[k] = _mm256_set1_epi32(-input[k * groups + g].correction);
        }
        // SAFETY: either two four-row panels at a distance of width,
        // or a contiguous eight-row panel with four 32-byte vectors.
        let a = unsafe { panels.as_ptr().add(g * size * if BLOCK { 2 } else { 1 }) };
        let b = if BLOCK { a } else { unsafe { a.add(width) } };
        let mut odd = [_mm256_setzero_si256(); N];
        for i in 0..4 {
            let v = unsafe {
                if BLOCK {
                    _mm256_loadu_si256(a.add(i * 32).cast())
                } else {
                    let lo = _mm_loadu_si128(a.add(i * 16).cast());
                    let hi = _mm_loadu_si128(b.add(i * 16).cast());
                    _mm256_inserti128_si256::<1>(_mm256_castsi128_si256(lo), hi)
                }
            };
            let parts = [
                _mm256_and_si256(v, mask),
                _mm256_and_si256(_mm256_srli_epi16::<4>(v), mask),
                _mm256_and_si256(_mm256_srli_epi16::<8>(v), mask),
                _mm256_srli_epi16::<12>(v),
            ];
            for k in 0..N {
                let pairs = &input[k * groups + g].pairs;
                for j in 0..4 {
                    let x = _mm256_set1_epi32(pairs[4 * i + j]);
                    let dot = _mm256_madd_epi16(parts[j], x);
                    // Only reorder integer additions. Keep more registers
                    // free in the prefill loop with four independent inputs.
                    if BLOCK && N <= 2 && j % 2 != 0 {
                        odd[k] = _mm256_add_epi32(odd[k], dot);
                    } else {
                        sum[k] = _mm256_add_epi32(sum[k], dot);
                    }
                }
            }
        }
        // SAFETY: the scale planes contain exactly 8 f32 or 8 bf16.
        let scales = unsafe {
            if BLOCK {
                if size == 80 {
                    _mm256_loadu_ps(a.add(128).cast())
                } else {
                    let both = _mm_loadu_si128(a.add(128).cast());
                    _mm256_castsi256_ps(_mm256_slli_epi32::<16>(_mm256_cvtepu16_epi32(both)))
                }
            } else if size == 80 {
                let lo = _mm_loadu_ps(a.add(64).cast());
                let hi = _mm_loadu_ps(b.add(64).cast());
                _mm256_insertf128_ps::<1>(_mm256_castps128_ps256(lo), hi)
            } else {
                let lo = _mm_loadl_epi64(a.add(64).cast());
                let hi = _mm_loadl_epi64(b.add(64).cast());
                let both = _mm_unpacklo_epi64(lo, hi);
                _mm256_castsi256_ps(_mm256_slli_epi32::<16>(_mm256_cvtepu16_epi32(both)))
            }
        };
        for k in 0..N {
            if BLOCK && N <= 2 {
                sum[k] = _mm256_add_epi32(sum[k], odd[k]);
            }
            let multiplier = _mm256_set1_ps(input[k * groups + g].factor);
            let v = _mm256_mul_ps(_mm256_cvtepi32_ps(sum[k]), multiplier);
            // No FMA or reassociation. Match the SSE2 group order exactly.
            acc[k] = _mm256_add_ps(acc[k], _mm256_mul_ps(v, scales));
        }
    }
    for k in 0..N {
        let offset = (pos + k) * job.rows + row;
        let mut result = [0.; 8];
        // SAFETY: exactly eight f32 destinations.
        unsafe { _mm256_storeu_ps(result.as_mut_ptr(), acc[k]) };
        for (d, x) in m.output[offset..offset + 8].iter().zip(result) {
            d.store(x.to_bits(), Ordering::Relaxed);
        }
    }
}

#[inline(never)]
#[target_feature(enable = "avx2")]
unsafe fn worker(job: &Job<'_>, first: Option<usize>, limit: usize) -> usize {
    // SAFETY: this callback entered with AVX2 enabled on this CPU.
    let timed = job.trial.is_some_and(|t| t.timed);
    let start = if timed { unsafe { timestamp() } } else { 0 };
    let written = unsafe {
        if let Some(t) = job.trial.filter(|t| t.port.vnni()) {
            // SAFETY: part verified support and entered the full XCR0 guard.
            if t.port.zmm() {
                vnni::rows::<16>(job, t.port, first, limit)
            } else {
                vnni::rows::<8>(job, t.port, first, limit)
            }
        } else if job.block {
            rows::<true>(job, first, limit)
        } else {
            rows::<false>(job, first, limit)
        }
    };
    _mm256_zeroupper();
    if let Some(trial) = job.trial {
        let ticks = if timed {
            unsafe { timestamp() }.wrapping_sub(start)
        } else {
            0
        };
        trial.record(
            job.inputs.len() / job.groups,
            (written / 8) * job.groups,
            ticks,
        );
    }
    written
}

// Timed only in diagnostics. Each interval stays on one CPU. LFENCE orders execution on
// either side of the TSC sample. Counts TSC ticks, not unhalted core cycles.
#[inline(always)]
pub(crate) unsafe fn timestamp() -> u64 {
    unsafe { _mm_lfence() };
    let t = unsafe { _rdtsc() };
    unsafe { _mm_lfence() };
    t
}

#[target_feature(enable = "avx2")]
unsafe fn rows<const BLOCK: bool>(job: &Job<'_>, mut first: Option<usize>, limit: usize) -> usize {
    let n = job.inputs.len() / job.groups;
    let width = job.size * job.groups;
    let mut written = 0;
    while written < limit {
        let chunk = match first.take() {
            Some(row) => job.chunk_at(row),
            None => job.chunk(),
        };
        let Some((m, start, end)) = chunk else { break };
        for row in (start..end).step_by(8) {
            let offset = row / 4 * width;
            let panels = &m.bytes[offset..offset + 2 * width];
            let mut pos = 0;
            // SAFETY: the caller enabled AVX2, and each call fits the batch.
            unsafe {
                while pos + 4 <= n {
                    batch::<4, BLOCK>(job, m, row, pos, panels);
                    pos += 4;
                }
                if pos + 2 <= n {
                    batch::<2, BLOCK>(job, m, row, pos, panels);
                    pos += 2;
                }
                if pos < n {
                    batch::<1, BLOCK>(job, m, row, pos, panels);
                }
            }
        }
        job.finished.fetch_add(end - start, Ordering::Release);
        written += end - start;
    }
    written
}

#[test]
fn host_feature_detection() {
    assert_eq!(available(), std::is_x86_feature_detected!("avx2"));
    println!("host_avx2={}", available());
}

/// Static capabilities for a single processor, owned by one Qwen4 request.
/// No vector context is held across guard boundaries. The scheduler pins
/// every job to the CPU that supplied this snapshot.
#[cfg(all(feature = "qwen4", target_os = "uefi"))]
pub(crate) struct Q4Cpu {
    local: LocalWide,
    initial: [u64; 8],
    mxcsr: u32,
    id: u32,
}

#[cfg(all(feature = "qwen4", target_os = "uefi"))]
impl Q4Cpu {
    fn mxcsr() -> u32 {
        let mut value = 0u32;
        // SAFETY: the x86_64 EFI target has SSE2 and the caller checked
        // CR0.TS/EM and CR4.OSFXSR.
        unsafe {
            core::arch::asm!("stmxcsr [{}]", in(reg) &mut value, options(nostack, preserves_flags))
        }
        value
    }

    pub(crate) fn capture(need_wide: bool) -> Option<Self> {
        let initial = status().ok()?;
        let cpu = __cpuid(1);
        let id = cpu.ebx >> 24;
        let local = LocalWide::read();
        let features = (1 << 12) | (1 << 29); // FMA, F16C
        if initial[1] != 0
            || initial[2] != 1
            || (need_wide
                && (cpu.ecx & features != features
                    || local.supported == 0
                    || __cpuid_count(7, 0).ebx & (1 << 31) == 0))
        {
            return None;
        }
        let mxcsr = Self::mxcsr();
        if mxcsr & !0x3f != 0x1f80 {
            return None;
        }
        Some(Self {
            local,
            initial,
            mxcsr,
            id,
        })
    }

    // Each vector guard already restores its own MXCSR. Scalar work
    // between guards, including routing and softmax on APs, can also set
    // sticky exception flags. Return those to their request-entry values.
    pub(crate) fn finish(&self) -> bool {
        if __cpuid(1).ebx >> 24 != self.id || status().ok() != Some(self.initial) {
            return false;
        }
        let current = Self::mxcsr();
        if current != self.mxcsr {
            // SAFETY: unmodified value captured on this CPU. LDMXCSR may
            // change exception flags, so do not claim preserves_flags.
            unsafe { core::arch::asm!("ldmxcsr [{}]", in(reg) &self.mxcsr, options(nostack)) }
        }
        // A changed control bit (e.g. rounding mode) is still a failure.
        (current ^ self.mxcsr) & !0x3f == 0 && Self::mxcsr() == self.mxcsr
    }

    /// SAFETY: the caller must stay on the captured CPU, run only bounded
    /// numerical code and avoid allocation, synchronization and firmware.
    pub(crate) unsafe fn guard(&self, run: impl FnOnce()) -> bool {
        state::wide_guard_with(self.local.supported, Some(&self.local.layout), run)
    }
}

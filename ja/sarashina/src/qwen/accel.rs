//! QW41 projections. One physical image, shared by the ARM fallback and
//! the direct VC4 kernels. Only the QPU output scratch needs invalidation.
#[cfg(target_os = "none")]
use crate::usb;
use crate::{
    net::{D, F, KV, VOCAB},
    BATCH,
};
#[cfg(target_os = "none")]
use core::fmt::Write;

#[cfg(target_os = "none")]
core::arch::global_asm!(
    ".set q4_double, 0",
    include_str!("../q4_cpu.S"),
    options(raw)
);

#[repr(C)]
struct Jobs {
    count: u32,
    bundles: [u32; 12],
    reuse_input: u32,
}

#[cfg(target_os = "none")]
extern "C" {
    fn sara_q4_two(code: *const u8, x: *const i32, n: usize, sums: *mut i64);
    fn sara_q4_one(code: *const u8, x: *const i32, n: usize) -> i64;
    fn hal_q_init() -> u32;
    fn hal_q_submit_direct(
        head: *const u8,
        tail: *const u8,
        head_bytes: u32,
        scales: *const f32,
        x: *const f32,
        m: u32,
        k: u32,
        group: u32,
        n: u32,
        stride: u32,
        jobs: *const Jobs,
    ) -> u32;
    fn hal_q_wait() -> u32;
    #[cfg(feature = "qwen-counters")]
    fn hal_q_count_start();
    #[cfg(feature = "qwen-counters")]
    fn hal_q_count_stop(v: *mut u32) -> u32;
    #[cfg(feature = "qwen-counters")]
    fn hal_q_max_us() -> u32;
    fn hal_q_output(count: u32) -> *const f32;
}

#[derive(Clone, Copy)]
pub struct Matrix<'a> {
    codes: &'a [u8],
    scales: &'a [f32],
    pub rows: usize,
    cols: usize,
}

pub fn floats(b: &[u8]) -> &[f32] {
    // Coefficients are IEEE-754 in little endian. Every bit pattern is
    // a valid f32 and both alignment and the exact length are checked.
    let (a, v, z) = unsafe { b.align_to::<f32>() };
    assert!(a.is_empty() && z.is_empty());
    v
}

// q_result is disjoint and 32-bit aligned. A non-finite float has
// (bits << 1) >= 0xff000000. Check every lane while copying it once.
#[cfg(all(target_os = "none", feature = "qwen-fast"))]
core::arch::global_asm!(
    r#"
    .text
    .balign 32
    .global qw_copy_checked
    .type qw_copy_checked, %function
qw_copy_checked:
    push {r4-r10,lr}
    mov r12,#0xff000000
2:
    pld [r0,#96]
    ldmia r0!, {r3-r10}
    cmp r12,r3,lsl #1
    cmphi r12,r4,lsl #1
    cmphi r12,r5,lsl #1
    cmphi r12,r6,lsl #1
    cmphi r12,r7,lsl #1
    cmphi r12,r8,lsl #1
    cmphi r12,r9,lsl #1
    cmphi r12,r10,lsl #1
    bls 3f
    stmia r1!, {r3-r10}
    subs r2,r2,#8
    bne 2b
3:
    mov r0,r2
    pop {r4-r10,pc}
    .size qw_copy_checked,.-qw_copy_checked
"#,
    options(raw)
);

#[cfg(all(target_os = "none", feature = "qwen-fast"))]
fn copy_checked(src: &[f32], dst: &mut [f32]) -> bool {
    extern "C" {
        fn qw_copy_checked(src: *const f32, dst: *mut f32, n: usize) -> usize;
    }
    assert!(src.len() == dst.len() && !src.is_empty() && src.len() % 8 == 0);
    // SAFETY: exactly 8 words are read and written per iteration.
    // Early exit leaves n positive. The caller rejects the entire result.
    unsafe { qw_copy_checked(src.as_ptr(), dst.as_mut_ptr(), src.len()) == 0 }
}

// Consume the GPU's completed, finite up-projection directly, with no
// temporary copy of the entire up tile. The gate is the destination.
#[cfg(all(target_os = "none", feature = "qwen-fast"))]
core::arch::global_asm!(
    r#"
    .text
    .balign 32
    .global qw_mul_checked
    .type qw_mul_checked, %function
qw_mul_checked:
    push {r4-r10,lr}
    vpush {d8-d11}
    vmrs lr,fpscr
    orr r3,lr,#0x70000
    vmsr fpscr,r3
    mov r12,#0xff000000
2:
    pld [r0,#96]
    pld [r1,#96]
    ldmia r0,{r3-r10}
    vldmia r1,{s16-s23}
    cmp r12,r3,lsl #1
    cmphi r12,r4,lsl #1
    cmphi r12,r5,lsl #1
    cmphi r12,r6,lsl #1
    cmphi r12,r7,lsl #1
    cmphi r12,r8,lsl #1
    cmphi r12,r9,lsl #1
    cmphi r12,r10,lsl #1
    bls 3f
    vldmia r0!,{s8-s15}
    vmul.f32 s16,s16,s8
    subs r2,r2,#8
    vstmia r1!,{s16-s23}
    bne 2b
3:
    vmsr fpscr,lr
    vpop {d8-d11}
    mov r0,r2
    pop {r4-r10,pc}
    .size qw_mul_checked,.-qw_mul_checked
"#,
    options(raw)
);

impl<'a> Matrix<'a> {
    pub fn read(b: &mut &'a [u8], rows: usize, cols: usize) -> Self {
        let n = rows * cols;
        assert!(rows.is_multiple_of(128) && cols.is_multiple_of(32) && cols <= F);
        #[cfg(feature = "qwen-fast")]
        let (codes, tail) = b.split_at(n * 5 / 8);
        #[cfg(feature = "qwen-fast")]
        let scales = codes;
        #[cfg(not(feature = "qwen-fast"))]
        let (codes, tail) = b.split_at(n / 2);
        #[cfg(not(feature = "qwen-fast"))]
        let (scales, tail) = tail.split_at(n / 8);
        *b = tail;
        Self {
            codes,
            scales: floats(scales),
            rows,
            cols,
        }
    }
    fn rows(self, start: usize, n: usize) -> Self {
        assert!(start.is_multiple_of(16) && n.is_multiple_of(16));
        let (a, b) = (start * self.cols, (start + n) * self.cols);
        #[cfg(feature = "qwen-fast")]
        assert!(start % 64 == 0 && n % 64 == 0);
        #[cfg(feature = "qwen-fast")]
        let (codes, scales) = (
            &self.codes[a * 5 / 8..b * 5 / 8],
            &self.scales[a * 5 / 32..b * 5 / 32],
        );
        #[cfg(not(feature = "qwen-fast"))]
        let (codes, scales) = (&self.codes[a / 2..b / 2], &self.scales[a / 32..b / 32]);
        Self {
            codes,
            scales,
            rows: n,
            cols: self.cols,
        }
    }
    fn word(&self, r: usize, c: usize) -> usize {
        if cfg!(feature = "qwen-fast") {
            (r / 64 * (self.cols / 32) + c / 32) * 1280 + (c % 32 / 8) * 256 + r % 64 * 4
        } else {
            r / 16 * (self.cols * 8) + c / 8 * 64 + r % 16 * 4
        }
    }
    fn scale(self, r: usize, g: usize) -> f32 {
        if cfg!(feature = "qwen-fast") {
            self.scales[(r / 64 * (self.cols / 32) + g) * 320 + 256 + r % 64]
        } else {
            self.scales[r * (self.cols / 32) + g]
        }
    }
    pub fn extract(&self, r: usize, dst: &mut [f32]) {
        assert_eq!(dst.len(), self.cols);
        for (j, chunk) in dst.chunks_exact_mut(8).enumerate() {
            let t = self.word(r, j * 8);
            let s = self.scale(r, j / 4);
            for i in 0..4 {
                let b = self.codes[t + i];
                chunk[i] = s * ((b & 15) as i32 - 8) as f32;
                chunk[i + 4] = s * ((b >> 4) as i32 - 8) as f32;
            }
        }
    }

    // A truly independent reference for the on-board self-test.
    fn dot(&self, row: usize, x: &[f32]) -> f32 {
        let mut w = [0.; F];
        self.extract(row, &mut w[..self.cols]);
        w.iter()
            .zip(x)
            .fold(0.0f64, |s, (&a, &b)| s + a as f64 * b as f64) as f32
    }

    #[cfg(target_os = "none")]
    fn arm(self, x: &[f32], out: &mut [f32]) {
        // Reserve only a single vector on the decode path.
        if x.len() == self.cols {
            self.arm_panel::<F>(x, out)
        } else {
            self.arm_panel::<{ BATCH * F }>(x, out)
        }
    }

    #[cfg(target_os = "none")]
    #[inline(never)]
    fn arm_panel<const CAP: usize>(self, x: &[f32], out: &mut [f32]) {
        #[repr(align(8))]
        struct Inputs<const N: usize>([i32; N]);
        let mut inputs = Inputs([0; CAP]);
        let k = self.cols;
        let n = x.len() / k;
        let groups = k / 32;
        let mut inv = [0f32; BATCH];
        let mut offsets = [[0i64; BATCH]; F / 32];
        assert!(n * k <= CAP && k.is_multiple_of(32) && self.codes.as_ptr() as usize % 4 == 0);
        // Pack adjacent positions in pairs, keeping the odd tail contiguous.
        // The same group of up to sixteen inputs now occupies only 2 KiB.
        for (a, src) in x.chunks_exact(k).enumerate() {
            let peak = src.iter().fold(0.0f32, |v, &x| v.max(x.abs()));
            inv[a] = if peak == 0. {
                1.
            } else {
                peak / (1u32 << 28) as f32
            };
            let step = if (a | 1) < n { 2 } else { 1 };
            for (g, chunk) in src.chunks_exact(32).enumerate() {
                let base = g * 32 * n + (a / 2) * 64 + a % 2;
                let mut sum = 0i64;
                for (i, &v) in chunk.iter().enumerate() {
                    let t = (v / inv[a]) as i32;
                    inputs.0[base + step * i] = t;
                    sum += t as i64;
                }
                offsets[g][a] = sum * 8;
            }
        }
        // Read a contiguous 256-byte code tile once for all positions,
        // then move forward. Offset subtraction is exact in i64 and the
        // per-output FP32 accumulation order is unchanged.
        for row in (0..self.rows).step_by(16) {
            let mut sum = [[0f32; BATCH]; 16];
            #[cfg(not(feature = "qwen-fast"))]
            let bundle = row * (k / 2);
            for (g, offset) in offsets[..groups].iter().enumerate() {
                if g % 32 == 0 {
                    crate::service();
                    if usb::cancelled() {
                        return;
                    }
                }
                let panel = &inputs.0[g * n * 32..(g + 1) * n * 32];
                #[cfg(not(feature = "qwen-fast"))]
                let tile = &self.codes[bundle + g * 256..bundle + (g + 1) * 256];
                #[cfg(feature = "qwen-fast")]
                let tile = {
                    #[repr(align(4))]
                    struct Strip([u8; 256]);
                    let mut data = Strip([0; 256]);
                    let base = self.word(row, g * 32);
                    for (w, d) in data.0.chunks_exact_mut(64).enumerate() {
                        d.copy_from_slice(&self.codes[base + w * 256..][..64]);
                    }
                    data
                };
                #[cfg(feature = "qwen-fast")]
                let tile = &tile.0;
                for (lane, sums) in sum.iter_mut().enumerate() {
                    let scale = self.scale(row + lane, g);
                    // Four aligned loads separated by 64 bytes per lane.
                    // Each pair consumes 64 i32s, or 32 for an odd final input.
                    let p = tile[lane * 4..].as_ptr();
                    for a in (0..n - 1).step_by(2) {
                        let mut result = [0i64; 2];
                        unsafe {
                            sara_q4_two(p, panel.as_ptr().add(a * 32), 32, result.as_mut_ptr())
                        }
                        sums[a] += (result[0] - offset[a]) as f32 * scale;
                        sums[a + 1] += (result[1] - offset[a + 1]) as f32 * scale;
                    }
                    if n % 2 == 1 {
                        let a = n - 1;
                        let v = unsafe { sara_q4_one(p, panel.as_ptr().add(a * 32), 32) };
                        sums[a] += (v - offset[a]) as f32 * scale;
                    }
                }
            }
            for (a, dst) in out.chunks_exact_mut(self.rows).enumerate() {
                for lane in 0..16 {
                    dst[row + lane] = sum[lane][a] * inv[a]
                }
            }
        }
    }
    #[cfg(not(target_os = "none"))]
    fn arm(self, x: &[f32], out: &mut [f32]) {
        for (src, dst) in x
            .chunks_exact(self.cols)
            .zip(out.chunks_exact_mut(self.rows))
        {
            for (r, y) in dst.iter_mut().enumerate() {
                *y = self.dot(r, src)
            }
        }
    }

    #[cfg(target_os = "none")]
    fn gpu(
        self,
        x: &[f32],
        n: usize,
        y: &mut [f32],
        stride: usize,
        reuse: bool,
        during: impl FnOnce(),
    ) -> Result<(), u32> {
        self.gpu_op::<false>(x, n, y, stride, reuse, during)
    }

    #[cfg(target_os = "none")]
    fn gpu_op<const GATE: bool>(
        self,
        x: &[f32],
        n: usize,
        y: &mut [f32],
        stride: usize,
        reuse: bool,
        during: impl FnOnce(),
    ) -> Result<(), u32> {
        assert!(
            n > 0
                && n <= BATCH
                && x.len() == n * self.cols
                && stride >= self.rows
                && y.len() >= (n - 1) * stride + self.rows
        );
        #[cfg(feature = "qwen-counters")]
        let mut last = stamp();
        let mut jobs = jobs(self.rows);
        jobs.reuse_input = reuse as u32;
        let p = self.codes.as_ptr();
        let scales = self.scales.as_ptr();
        // The job never crosses a bank. The HAL borrows p and the scale
        // plane read-only. The first job copies x, subsequent jobs may
        // reuse that copy. It owns the output until wait.
        #[cfg(feature = "qwen-counters")]
        unsafe {
            hal_q_count_start()
        }
        let err = unsafe {
            hal_q_submit_direct(
                p,
                p,
                (self.rows * self.cols / 2) as u32,
                scales,
                x.as_ptr(),
                self.rows as u32,
                self.cols as u32,
                32,
                n as u32,
                self.cols as u32,
                &jobs,
            )
        };
        if err != 0 {
            return Err(err);
        }
        // This callback can only touch a disjoint, completed gate.
        // Wait even if service() observed a USB cancellation.
        #[cfg(feature = "qwen-counters")]
        record(8, &mut last);
        #[cfg(feature = "qwen-fast")]
        if GATE {
            assert_eq!(stride, F);
            for row in y.chunks_mut(F) {
                crate::net::activate_slice(&mut row[..self.rows]);
                crate::service();
            }
        }
        during();
        #[cfg(feature = "qwen-counters")]
        record(9, &mut last);
        let err = unsafe { hal_q_wait() };
        #[cfg(feature = "qwen-counters")]
        unsafe {
            let mut c = [0u32; 6];
            if hal_q_count_stop(c.as_mut_ptr()) != 0 {
                COUNTS[0] += 1;
                COUNTS[1] += hal_q_max_us() as u64;
                for (i, v) in c.into_iter().enumerate() {
                    COUNTS[i + 2] += u64::from(v);
                }
            }
        }
        if err != 0 {
            return Err(err);
        }
        #[cfg(feature = "qwen-counters")]
        record(10, &mut last);
        let len = n * self.rows;
        let out = unsafe { hal_q_output(len as u32) };
        if out.is_null() {
            return Err(13);
        }
        #[cfg(feature = "qwen-counters")]
        record(11, &mut last);
        // Do not retain this slice past the next synchronous submission.
        let values = unsafe { core::slice::from_raw_parts(out, len) };
        for (a, src) in values.chunks_exact(self.rows).enumerate() {
            let dst = &mut y[a * stride..a * stride + self.rows];
            #[cfg(feature = "qwen-fast")]
            if GATE {
                extern "C" {
                    fn qw_mul_checked(src: *const f32, dst: *mut f32, n: usize) -> usize;
                }
                assert!(src.len() == dst.len() && !src.is_empty() && src.len() % 8 == 0);
                if unsafe { qw_mul_checked(src.as_ptr(), dst.as_mut_ptr(), src.len()) } != 0 {
                    return Err(14);
                }
            } else if !copy_checked(src, dst) {
                return Err(14);
            }
            #[cfg(not(feature = "qwen-fast"))]
            {
                if src.iter().any(|v| !v.is_finite()) {
                    return Err(14);
                }
                dst.copy_from_slice(src);
            }
        }
        #[cfg(feature = "qwen-counters")]
        record(12, &mut last);
        Ok(())
    }

    #[cfg(target_os = "none")]
    fn tiles(self, x: &[f32], y: &mut [f32], same: bool, mut during: impl FnMut(usize, usize)) {
        let n = x.len() / self.cols;
        // 3840 = 12 workers × 20 bundles × 16 lanes. FFN has two
        // equally sized tiles, down has one uninterrupted 4864-wide row.
        let tile = if self.rows == F { F / 2 } else { 3840 };
        for r in (0..self.rows).step_by(tile) {
            crate::service();
            if usb::cancelled() || failed() {
                return;
            }
            let part = self.rows(r, tile.min(self.rows - r));
            let reuse = cfg!(feature = "qwen-shared") && (r != 0 || same);
            if let Err(e) = part.gpu(x, n, &mut y[r..], self.rows, reuse, || during(r, part.rows)) {
                fail(e);
                return;
            }
        }
    }

    #[cfg(all(target_os = "none", feature = "qwen-fast"))]
    pub fn head(self, x: &[f32], y: &mut [f32]) -> Option<crate::net::Prediction> {
        use crate::net::Prediction;
        if !active() {
            return None;
        }
        const TILE: usize = 3840;
        // Only the last tile contains padding. It needs two valid
        // candidates to merge its local top two into the global list.
        const _: () =
            assert!(crate::text::PIECES <= VOCAB && crate::text::PIECES >= VOCAB / TILE * TILE + 2);
        assert!(self.rows == VOCAB && self.cols == D && x.len() == D && y.len() == VOCAB);
        let mut best = Prediction {
            best: 0,
            second: 0,
            score: f32::NEG_INFINITY,
            runner: f32::NEG_INFINITY,
        };
        let mut rank = |start: usize, completed: &[f32]| {
            let part = Prediction::ranked(completed);
            best.insert(start + part.best, part.score);
            best.insert(start + part.second, part.runner);
        };
        let mut prev = 0;
        for r in (0..self.rows).step_by(TILE) {
            crate::service();
            if usb::cancelled() || failed() {
                return None;
            }
            let m = self.rows(r, TILE.min(self.rows - r));
            let (done, next) = y.split_at_mut(r);
            if let Err(e) = m.gpu(x, 1, next, self.rows, r != 0, || {
                if r != 0 {
                    rank(prev, &done[prev..])
                }
            }) {
                fail(e);
                return None;
            }
            prev = r;
        }
        rank(prev, &y[prev..crate::text::PIECES]);
        Some(best)
    }

    // Submit the first rows last. Their input is already in q_input,
    // and the caller can use the completed suffix until hal_q_wait.
    #[cfg(all(target_os = "none", feature = "qwen-fast"))]
    pub fn split_qkv(
        self,
        x: &[f32],
        y: &mut [f32],
        cut: usize,
        during: impl FnOnce(&mut [f32]),
    ) -> bool {
        if !active() || x.len() != D {
            return false;
        }
        assert!(self.rows == D + 2 * KV && y.len() == self.rows && self.cols == D);
        let (prefix, suffix) = y.split_at_mut(cut);
        self.rows(cut, suffix.len()).apply(x, suffix);
        if !failed() && !usb::cancelled() {
            if let Err(e) = self
                .rows(0, cut)
                .gpu(x, 1, prefix, cut, true, || during(suffix))
            {
                fail(e);
            }
        }
        true
    }

    pub fn apply(self, x: &[f32], y: &mut [f32]) {
        let n = x.len() / self.cols;
        assert!(n > 0 && n <= BATCH && x.len() == n * self.cols && y.len() == self.rows * n);
        #[cfg(target_os = "none")]
        if active() {
            return self.tiles(x, y, false, |_, _| {});
        }
        self.arm(x, y)
    }

    // No reuse flag persists across calls or layers. Keep x borrowed
    // through both projections and never reuse the QPU scratch on error.
    pub fn gate_up(self, up: Self, x: &[f32], gate: &mut [f32], out: &mut [f32]) -> bool {
        assert!(
            self.rows == F
                && up.rows == F
                && self.cols == D
                && up.cols == D
                && gate.len() == out.len()
        );
        self.apply(x, gate);
        #[cfg(target_os = "none")]
        if failed() || usb::cancelled() {
            return false;
        }
        #[cfg(all(target_os = "none", feature = "qwen-fast"))]
        if active() {
            for start in [0, F / 2] {
                crate::service();
                if usb::cancelled() {
                    break;
                }
                if let Err(e) = up.rows(start, F / 2).gpu_op::<true>(
                    x,
                    x.len() / D,
                    &mut gate[start..],
                    F,
                    true,
                    || {},
                ) {
                    fail(e);
                    break;
                }
            }
            return true;
        }
        #[cfg(all(
            target_os = "none",
            feature = "qwen-shared",
            not(feature = "qwen-fast")
        ))]
        if active() {
            up.tiles(x, out, true, |start, len| {
                crate::net::activate(gate, start, len);
            });
            return false;
        }
        up.apply(x, out);
        crate::net::activate(gate, 0, F);
        false
    }
}

fn jobs(rows: usize) -> Jobs {
    assert!(rows.is_multiple_of(128) && rows > 0 && rows <= 4096);
    let n = rows / 16;
    let k = n.min(12);
    let mut j = Jobs {
        count: k as u32,
        bundles: [0; 12],
        reuse_input: 0,
    };
    for i in 0..k {
        j.bundles[i] = (n / k + usize::from(i < n % k)) as u32
    }
    j
}

#[cfg(all(feature = "qwen-counters", target_os = "none"))]
pub(crate) static mut COUNTS: [u64; 17] = [0; 17];

#[cfg(all(feature = "qwen-counters", target_os = "none"))]
pub(crate) fn stamp() -> u32 {
    unsafe { core::ptr::read_volatile(0x2000_3004 as *const u32) }
}
#[cfg(all(feature = "qwen-counters", target_os = "none"))]
pub(crate) fn record(bucket: usize, last: &mut u32) {
    let t = stamp();
    unsafe {
        COUNTS[bucket] += t.wrapping_sub(*last) as u64;
    }
    *last = t;
}

// The bare-metal USB loop owns these flags, with interrupts disabled.
// No poll callback changes accelerator state.
#[cfg(target_os = "none")]
static mut VERIFIED: bool = false;
#[cfg(target_os = "none")]
static mut RUN_GPU: bool = false;
#[cfg(target_os = "none")]
static mut FAULT: u32 = 0;
#[cfg(target_os = "none")]
pub fn verified() -> bool {
    unsafe { VERIFIED }
}
#[cfg(target_os = "none")]
fn active() -> bool {
    unsafe { RUN_GPU }
}
#[cfg(target_os = "none")]
fn fail(code: u32) {
    unsafe {
        FAULT = code;
        VERIFIED = false;
    }
}
#[cfg(target_os = "none")]
pub fn failed() -> bool {
    unsafe { FAULT != 0 }
}
#[cfg(target_os = "none")]
pub fn begin(mode: u8) -> Result<(), &'static str> {
    if mode == b'Y' && !verified() {
        return Err("verify-first");
    }
    unsafe {
        RUN_GPU = mode == b'Y';
        FAULT = 0
    }
    Ok(())
}
#[cfg(target_os = "none")]
pub fn diagnostic(out: &mut impl Write) {
    let _ = write!(out, "FAULT qwen qpu={}\r\n", unsafe { FAULT });
}

// The normalized VC4 .8*f unpack and its compensating multiplier
// must recover the exact integer, not just a close approximation.
// Exercise both nibbles in each byte of all four words, two groups,
// and every lane using a one-hot input. The probe remains valid even
// if a timed-out job is still reading from it.
#[cfg(all(target_os = "none", feature = "qwen-fast"))]
fn check_codes(out: &mut impl Write) -> Result<usize, &'static str> {
    const M: usize = 128;
    const K: usize = 64;
    #[repr(align(64))]
    struct Probe([u8; M * K * 5 / 8]);
    const fn nibble(row: usize, col: usize) -> u8 {
        ((row + row / 16 * 3 + 7 * col + col / 32) & 15) as u8
    }
    static PROBE: Probe = {
        let mut p = Probe([0; M * K * 5 / 8]);
        let mut r = 0;
        while r < M {
            let mut j = 0;
            while j < K {
                let base = (r / 64 * (K / 32) + j / 32) * 1280 + r % 64 * 4;
                let b = base + (j % 32 / 8) * 256 + j % 4;
                p.0[b] |= nibble(r, j) << ((j / 4 % 2) * 4);
                let scale = if j < 32 { 1f32 } else { -1f32 };
                p.0[base + 1024 + j % 4] = scale.to_le_bytes()[j % 4];
                j += 1;
            }
            r += 1;
        }
        p
    };
    let matrix = Matrix::read(&mut &PROBE.0[..], M, K);
    let mut x = [0f32; K];
    let mut y = [0f32; M];
    for c in 0..K {
        crate::service();
        if usb::cancelled() {
            return Err("dropped");
        }
        x[c] = 1.;
        if let Err(e) = matrix.gpu(&x, 1, &mut y, M, false, || {}) {
            fail(e);
            diagnostic(out);
            return Err("gpu-probe");
        }
        x[c] = 0.;
        for (r, &v) in y.iter().enumerate() {
            let want = (nibble(r, c) as i32 - 8) as f32 * if c < 32 { 1.0 } else { -1.0 };
            if v != want {
                let _ = write!(
                    out,
                    "FAULT q4 row={r} col={c} want={:08x} got={:08x}\r\n",
                    want.to_bits(),
                    v.to_bits()
                );
                fail(16);
                return Err("gpu-unpack");
            }
        }
    }
    Ok(M * K)
}

#[cfg(target_os = "none")]
pub fn check(file: &[u8], out: &mut impl Write) -> Result<(), &'static str> {
    unsafe {
        VERIFIED = false;
        RUN_GPU = false;
        FAULT = 0
    }
    let e = unsafe { hal_q_init() };
    if e != 0 {
        fail(e);
        diagnostic(out);
        return Err("gpu-init");
    }
    let mut blob = &file[64..];
    let embed = Matrix::read(&mut blob, VOCAB, D);
    let mut blob = &blob[4 * (4 * D + 2 * KV)..]; // final RMS, two layer RMS and Q/K/V biases
    let qkv = Matrix::read(&mut blob, D + 2 * KV, D);
    let o = Matrix::read(&mut blob, D, D);
    let gate = Matrix::read(&mut blob, F, D);
    let up = Matrix::read(&mut blob, F, D);
    let down = Matrix::read(&mut blob, D, F);
    let mut x = [0f32; BATCH * F];
    let mut y = [0f32; BATCH * 4096];
    for (i, v) in x.iter_mut().enumerate() {
        *v = ((i * 71 + i / 13 + 31) % 251) as f32 / 128. - 0.9375
    }
    #[cfg(feature = "qwen-fast")]
    let mut count = check_codes(out)?;
    #[cfg(not(feature = "qwen-fast"))]
    let mut count = 0;
    let mut worst = 0f32;
    for (m, n) in [
        (qkv, 1),
        (o, 2),
        (gate.rows(0, F / 2), 3),
        (up.rows(F / 2, F / 2), 4),
        (down, 1),
        (down, 2),
        (down, 16),
        (qkv, 15),
        (embed.rows(0, 3840), 1),
        (embed.rows(VOCAB - 2176, 2176), 1),
    ] {
        crate::service();
        if usb::cancelled() {
            return Err("dropped");
        }
        if let Err(e) = m.gpu(&x[..m.cols * n], n, &mut y, m.rows, false, || {}) {
            fail(e);
            diagnostic(out);
            return Err("gpu-submit");
        }
        // Every input, first and last row of every worker and a rotating
        // lane per bundle. Test all shapes, tail, pair and quad padding.
        let j = jobs(m.rows);
        let mut first = 0;
        for &bundles in &j.bundles[..j.count as usize] {
            let last = first + bundles as usize * 16 - 1;
            for row in (first..=last)
                .step_by(16)
                .map(|v| v + ((v / 16) % 16))
                .chain([first, last])
            {
                for a in 0..n {
                    let want = m.dot(row, &x[a * m.cols..(a + 1) * m.cols]);
                    let got = y[a * m.rows + row];
                    let rel = (want - got).abs() / (1. + want.abs());
                    if !rel.is_finite() || rel > 0.0002 {
                        let _ = write!(
                            out,
                            "FAULT shape={}x{} n={n} row={row} lane={a} want={:08x} got={:08x}\r\n",
                            m.rows,
                            m.cols,
                            want.to_bits(),
                            got.to_bits()
                        );
                        fail(15);
                        return Err("gpu-mismatch");
                    }
                    worst = worst.max(rel);
                    count += 1;
                }
            }
            first = last + 1;
            crate::service();
        }
        let _ = write!(out, "QCHECK {} {} {n} {count}\r\n", m.rows, m.cols);
    }
    unsafe { VERIFIED = true }
    let _ = write!(out, "QPASS {count} {:08x}\r\n", worst.to_bits());
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn distribution() {
        assert_eq!(VOCAB % 3840, 2176);
        for rows in [128, 384, 768, D, D + KV * 2, F / 2, 3840, VOCAB % 3840] {
            let j = jobs(rows);
            assert_eq!(j.bundles.iter().sum::<u32>() as usize, rows / 16);
            let active = &j.bundles[..j.count as usize];
            assert!(active.iter().all(|&a| a > 0));
            assert_eq!(active.len() % 4, 0);
            for four in active.chunks_exact(4) {
                assert!(four.iter().all(|&count| count == four[0]));
            }
        }
    }
}

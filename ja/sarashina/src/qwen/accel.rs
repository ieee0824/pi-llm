//! QW41 projections. One physical image, shared by the ARM fallback and
//! the direct VC4 kernels. Only the QPU output scratch needs invalidation.
#[cfg(target_os = "none")]
use crate::usb;
#[cfg(feature = "qwen-factors")]
#[path = "factors.rs"]
pub(crate) mod factors;
#[cfg(all(
    target_os = "none",
    any(feature = "qwen-cross", feature = "qwen-paired-ff")
))]
#[path = "ff.rs"]
mod ff;
#[cfg(feature = "qwen-hot")]
#[path = "hot.rs"]
pub(crate) mod hot;
#[cfg(feature = "qwen-packed8")]
#[path = "packed.rs"]
pub(crate) mod packed;
#[cfg(feature = "qwen-timing")]
#[path = "phases.rs"]
pub(crate) mod phases;
#[cfg(feature = "qwen-rank")]
#[path = "rank.rs"]
mod rank;
#[cfg(feature = "qwen-rescue")]
#[path = "rescue.rs"]
mod rescue;
#[cfg(feature = "qwen-weave")]
use crate::sfm::stripe::WOVEN;
#[cfg(all(
    feature = "qwen-weave",
    any(
        feature = "qwen-join",
        feature = "qwen-scan",
        feature = "qwen-half",
        feature = "qwen-center"
    )
))]
compile_error!("mixed Qwen embedding layouts are not supported");
#[cfg(all(
    feature = "qwen-plane",
    any(
        feature = "qwen-half",
        feature = "qwen-center",
        feature = "qwen-scan",
        feature = "qwen-weave",
        feature = "qwen-two"
    )
))]
compile_error!("plane is a standalone QW41 layout");
#[cfg(all(
    feature = "qwen-paired-ff",
    any(feature = "qwen-three", feature = "qwen-six")
))]
compile_error!("paired gate/up needs two 768-row panels");
#[cfg(all(
    feature = "qwen-depth3",
    any(
        feature = "qwen-paired-ff",
        feature = "qwen-three",
        feature = "qwen-six",
        feature = "qwen-plane-qkv",
        feature = "qwen-stage-ff",
        feature = "qwen-mid",
        feature = "qwen-mix"
    )
))]
compile_error!("three-position verification requires the four-slot FFN and final-state guide");

#[cfg(all(target_os = "none", feature = "qwen-depth3"))]
pub(crate) fn with_three<T>(op: impl FnOnce() -> T) -> T {
    extern "C" {
        fn hal_q_depth3(enabled: u32);
    }
    // One inference thread. Clear the mode on cancellation and GPU error
    // as well, before returning to the USB or ordinary prefill code.
    unsafe { hal_q_depth3(1) };
    let v = op();
    unsafe { hal_q_depth3(0) };
    v
}

#[cfg(target_os = "none")]
#[inline(always)]
pub(crate) fn three(n: usize) -> bool {
    #[cfg(feature = "qwen-depth3")]
    {
        extern "C" {
            fn hal_q_depth3_active() -> u32;
        }
        n == 3 && unsafe { hal_q_depth3_active() != 0 }
    }
    #[cfg(not(feature = "qwen-depth3"))]
    {
        let _ = n;
        false
    }
}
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
    #[cfg(feature = "qwen-plane")]
    panel: u32,
    #[cfg(feature = "qwen-ping")]
    bank: u32,
    #[cfg(feature = "qwen-direct-o")]
    direct_o: u32,
}

#[cfg(any(
    feature = "qwen-center",
    feature = "qwen-two",
    feature = "qwen-bank",
    feature = "qwen-plane",
    test
))]
#[path = "center.rs"]
mod center;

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
    #[cfg(feature = "qwen-weave")]
    fn hal_q_scan(width: u32);
    fn hal_q_wait() -> u32;
    #[cfg(feature = "qwen-counters")]
    fn hal_q_count_start();
    #[cfg(feature = "qwen-counters")]
    fn hal_q_count_stop(v: *mut u32) -> u32;
    #[cfg(feature = "qwen-counters")]
    fn hal_q_max_us() -> u32;
    #[cfg(feature = "qwen-shapes")]
    fn hal_q_min_us() -> u32;
    fn hal_q_output(count: u32) -> *const f32;
}

#[derive(Clone, Copy)]
pub struct Matrix<'a> {
    codes: &'a [u8],
    scales: &'a [f32],
    #[cfg(feature = "qwen-weave")]
    woven: bool,
    #[cfg(feature = "qwen-lex")]
    lexical: bool,
    #[cfg(feature = "qwen-plane")]
    panel: usize,
    #[cfg(feature = "qwen-plane")]
    pitch: usize,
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

// Checked copies and gated products each advance 8 floats per iteration.
// The bounded hint points four iterations ahead, and is omitted when
// that element would be at or past the end of the current slice.
#[cfg(all(target_os = "none", feature = "qwen-fast", feature = "qwen-bounded"))]
macro_rules! checked_hint_config {
    () => {
        ".set QW_BOUNDED_HINT,128"
    };
}
#[cfg(all(
    target_os = "none",
    feature = "qwen-fast",
    not(feature = "qwen-bounded")
))]
macro_rules! checked_hint_config {
    () => {
        ""
    };
}

// q_result is disjoint and 32-bit aligned. A non-finite float has
// (bits << 1) >= 0xff000000. Check every lane while copying it once.
#[cfg(all(target_os = "none", feature = "qwen-fast"))]
core::arch::global_asm!(
    checked_hint_config!(),
    r#"
    .text
    .balign 32
    .global qw_copy_checked
    .type qw_copy_checked, %function
qw_copy_checked:
    push {r4-r10,lr}
    mov r12,#0xff000000
2:
    .ifdef QW_BOUNDED_HINT
    cmp r2,#(QW_BOUNDED_HINT/4)
    bls 8f
    pld [r0,#QW_BOUNDED_HINT]
8:
    .else
    pld [r0,#96]
    .endif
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
    checked_hint_config!(),
    r#"
    .text
    .fpu vfp
    .balign 32
    .global qw_mul_checked
    .type qw_mul_checked, %function
qw_mul_checked:
    push {{r4-r10,lr}}
    vpush {{d8-d11}}
    vmrs lr,fpscr
    orr r3,lr,#0x70000
    vmsr fpscr,r3
    mov r12,#0xff000000
2:
    .ifdef QW_BOUNDED_HINT
    cmp r2,#(QW_BOUNDED_HINT/4)
    bls 8f
    pld [r0,#QW_BOUNDED_HINT]
    pld [r1,#QW_BOUNDED_HINT]
8:
    .else
    pld [r0,#96]
    pld [r1,#96]
    .endif
    ldmia r0,{{r3-r10}}
    vldmia r1,{{s16-s23}}
    .if {early}
    @ No store before the last finite test. FPSCR is restored on failure.
    vldmia r0!,{{s8-s15}}
    vmul.f32 s16,s16,s8
    .endif
    cmp r12,r3,lsl #1
    cmphi r12,r4,lsl #1
    cmphi r12,r5,lsl #1
    cmphi r12,r6,lsl #1
    cmphi r12,r7,lsl #1
    cmphi r12,r8,lsl #1
    cmphi r12,r9,lsl #1
    cmphi r12,r10,lsl #1
    bls 3f
    .if !{early}
    vldmia r0!,{{s8-s15}}
    vmul.f32 s16,s16,s8
    .endif
    subs r2,r2,#8
    vstmia r1!,{{s16-s23}}
    bne 2b
3:
    vmsr fpscr,lr
    vpop {{d8-d11}}
    mov r0,r2
    pop {{r4-r10,pc}}
    .size qw_mul_checked,.-qw_mul_checked
"#,
    early = const cfg!(feature = "qwen-early-mul") as u32,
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
            #[cfg(feature = "qwen-weave")]
            woven: rows == VOCAB,
            #[cfg(feature = "qwen-lex")]
            lexical: rows == VOCAB && cols == D,
            #[cfg(feature = "qwen-plane")]
            panel: crate::sfm::stripe::panel_rows(rows, cols),
            #[cfg(feature = "qwen-plane")]
            pitch: crate::sfm::stripe::panel_width(rows, cols),
            rows,
            cols,
        }
    }
    #[cfg(feature = "qwen-plane")]
    fn block_rows(&self) -> usize {
        if cfg!(feature = "qwen-row-linear") && self.pitch == 192 {
            768
        } else {
            self.pitch
        }
    }
    #[cfg(feature = "qwen-plane")]
    fn panel_word(&self, r: usize, g: usize, w: usize) -> usize {
        #[cfg(feature = "qwen-lex")]
        if self.lexical {
            return crate::sfm::stripe::lexical_word(r, g, w);
        }
        #[cfg(feature = "qwen-cluster")]
        if self.pitch == 1536 && self.cols == D {
            return crate::sfm::stripe::cluster_word(r, g, w);
        }
        let block = if cfg!(feature = "qwen-row-linear") && self.pitch == 192 {
            (r / 768 * (self.cols / 32) + (g & !3) + r % 768 / 192) * 4 + g % 4
        } else {
            r / self.pitch * (self.cols / 32) + g
        };
        (block * 5 + w) * self.pitch + r % self.pitch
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
            #[cfg(feature = "qwen-weave")]
            woven: self.woven && start < WOVEN,
            #[cfg(feature = "qwen-lex")]
            lexical: self.lexical && start < self.panel,
            #[cfg(feature = "qwen-plane")]
            pitch: self.pitch,
            #[cfg(feature = "qwen-plane")]
            panel: if start < self.panel {
                let block = self.block_rows();
                assert!(start % block == 0 && n % block == 0 && start + n <= self.panel);
                n
            } else {
                0
            },
            rows: n,
            cols: self.cols,
        }
    }
    #[cfg(target_os = "none")]
    fn span(self, start: usize, max: usize) -> usize {
        #[cfg(feature = "qwen-plane")]
        if start < self.panel {
            let block = self.block_rows();
            assert!(max >= block);
            return (max / block * block).min(self.panel - start);
        }
        max.min(self.rows - start)
    }
    fn word(&self, r: usize, c: usize) -> usize {
        #[cfg(feature = "qwen-plane")]
        if r < self.panel {
            return self.panel_word(r, c / 32, c % 32 / 8) * 4;
        }
        #[cfg(feature = "qwen-weave")]
        if self.woven && r < WOVEN {
            return (r / 192 * (self.cols / 32) + c / 32) * 3840 + (c % 32 / 8) * 768 + r % 192 * 4;
        }
        if cfg!(feature = "qwen-fast") {
            (r / 64 * (self.cols / 32) + c / 32) * 1280 + (c % 32 / 8) * 256 + r % 64 * 4
        } else {
            r / 16 * (self.cols * 8) + c / 8 * 64 + r % 16 * 4
        }
    }
    fn scale(self, r: usize, g: usize) -> f32 {
        #[cfg(feature = "qwen-plane")]
        if r < self.panel {
            return self.scales[self.panel_word(r, g, 4)];
        }
        #[cfg(feature = "qwen-weave")]
        if self.woven && r < WOVEN {
            return self.scales[(r / 192 * (self.cols / 32) + g) * 960 + 768 + r % 192];
        }
        #[cfg(feature = "qwen-half")]
        {
            let off =
                (r / 64 * (self.cols / 32) + (g & !1)) * 1280 + 1024 + (r % 64) * 4 + 2 * (g % 2);
            crate::sfm::stripe::expand(u16::from_le_bytes([self.codes[off], self.codes[off + 1]]))
        }
        #[cfg(not(feature = "qwen-half"))]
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
                    for (w, d) in data.0.chunks_exact_mut(64).enumerate() {
                        #[cfg(feature = "qwen-lex")]
                        if self.lexical {
                            // In the embedding, adjacent IDs use different
                            // streams. Reconstruct the 16-lane ARM tile.
                            for (lane, dst) in d.chunks_exact_mut(4).enumerate() {
                                let a = self.word(row + lane, g * 32 + w * 8);
                                dst.copy_from_slice(&self.codes[a..][..4]);
                            }
                            continue;
                        }
                        let offset = self.word(row, g * 32 + w * 8);
                        d.copy_from_slice(&self.codes[offset..][..64]);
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
        self.gpu_op::<false, false>(
            x,
            n,
            y,
            stride,
            reuse,
            #[cfg(feature = "qwen-ping")]
            None,
            |_| during(),
        )
    }

    #[cfg(all(feature = "qwen-counters", target_os = "none"))]
    fn count_job<const GATE: bool>(self, n: usize) {
        #[cfg(not(feature = "qwen-widths"))]
        let _ = n;
        unsafe {
            let mut c = [0u32; 15];
            if hal_q_count_stop(c.as_mut_ptr()) != 0 {
                #[cfg(feature = "qwen-shapes")]
                {
                    let slot = match (self.cols, self.rows, GATE) {
                        (F, 128, _) => 7,
                        (D, 256, false) => 8,
                        (D, 256, true) => 9,
                        (F, _, _) => 5,
                        (D, 384, _) => 0,
                        (D, 768 | 1152, _) => 1,
                        (D, D, _) => 2,
                        (D, F | 2432 | 4608 | 2304, false) => 3,
                        (D, F | 2432 | 4608 | 2304, true) => 4,
                        _ => 6,
                    };
                    #[cfg(feature = "qwen-widths")]
                    add_width(slot, n, &c);
                    for (idx, n) in [
                        1,
                        hal_q_min_us(),
                        hal_q_max_us(),
                        c[0],
                        c[1],
                        c[6],
                        c[11],
                        c[5],
                    ]
                    .into_iter()
                    .enumerate()
                    {
                        SHAPES[slot][idx] += u64::from(n);
                    }
                }
                COUNTS[0] += 1;
                COUNTS[1] += hal_q_max_us() as u64;
                for (i, v) in c.into_iter().enumerate() {
                    COUNTS[if i < 6 { i + 2 } else { i + 11 }] += u64::from(v);
                }
            }
        }
    }

    #[cfg(target_os = "none")]
    // A staged producer can both validate and activate the previous bank
    // in the callback. In that case only the multiply remains at return.
    #[inline(always)]
    fn gpu_op<const GATE: bool, const ACTIVATED: bool>(
        self,
        x: &[f32],
        n: usize,
        y: &mut [f32],
        stride: usize,
        reuse: bool,
        #[cfg(feature = "qwen-ping")] bank: Option<(u32, &mut *const f32)>,
        during: impl FnOnce(&mut [f32]),
    ) -> Result<(), u32> {
        self.gpu_collect::<GATE, ACTIVATED, false, false>(
            x,
            n,
            y,
            stride,
            reuse,
            #[cfg(feature = "qwen-ping")]
            bank,
            during,
        )
    }

    #[cfg(target_os = "none")]
    fn gpu_collect<
        const GATE: bool,
        const ACTIVATED: bool,
        const ADD: bool,
        const DIRECT_O: bool,
    >(
        self,
        x: &[f32],
        n: usize,
        y: &mut [f32],
        stride: usize,
        reuse: bool,
        #[cfg(feature = "qwen-ping")] bank: Option<(u32, &mut *const f32)>,
        during: impl FnOnce(&mut [f32]),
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
        #[cfg(feature = "qwen-phases")]
        let start = stamp();
        let mut jobs = jobs(self.rows);
        jobs.reuse_input = reuse as u32;
        #[cfg(feature = "qwen-direct-o")]
        {
            jobs.direct_o = DIRECT_O as u32;
        }
        #[cfg(feature = "qwen-ping")]
        if let Some((no, _)) = bank.as_ref() {
            assert!(!GATE && n <= 2 && (1..=2).contains(no));
            jobs.bank = *no;
        }
        #[cfg(feature = "qwen-plane")]
        {
            assert!(self.panel == 0 || self.panel == self.rows);
            jobs.panel = if self.panel == 0 {
                0
            } else {
                (self.pitch / 192) as u32
            };
        }
        let p = self.codes.as_ptr();
        let scales = self.scales.as_ptr();
        // The job never crosses a bank. The HAL borrows p and the scale
        // plane read-only. The first job copies x, subsequent jobs may
        // reuse that copy. It owns the output until wait.
        #[cfg(feature = "qwen-counters")]
        unsafe {
            hal_q_count_start()
        }
        #[cfg(feature = "qwen-weave")]
        if self.woven {
            assert!(n == 1 && self.rows % 192 == 0);
            unsafe { hal_q_scan(12) };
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
        #[cfg(feature = "qwen-weave")]
        if self.woven {
            unsafe { hal_q_scan(0) };
        }
        if err != 0 {
            return Err(err);
        }
        // Use only disjoint, completed data in the callback (the gate,
        // a previous output tile, or the other DMA bank).
        // Wait even if service() observed a USB cancellation.
        #[cfg(feature = "qwen-counters")]
        record(8, &mut last);
        #[cfg(feature = "qwen-phases")]
        let submitted = stamp();
        during(y);
        #[cfg(feature = "qwen-fast")]
        if GATE && !ACTIVATED {
            assert_eq!(stride, F);
            for row in y.chunks_mut(F) {
                crate::net::activate_slice(&mut row[..self.rows]);
                crate::service();
            }
        }
        #[cfg(feature = "qwen-counters")]
        record(9, &mut last);
        #[cfg(feature = "qwen-phases")]
        let prepared = stamp();
        let err = unsafe { hal_q_wait() };
        #[cfg(feature = "qwen-phases")]
        let completed = stamp();
        #[cfg(feature = "qwen-counters")]
        self.count_job::<GATE>(n);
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
        #[cfg(feature = "qwen-ping")]
        if let Some((_, dst)) = bank {
            *dst = out;
            return Ok(());
        }
        // Do not retain this slice past the next synchronous submission.
        let values = unsafe { core::slice::from_raw_parts(out, len) };
        // q_plane2 can drain both positions in one VPM transfer per
        // 768-row panel. All other kernels write entire positions.
        #[cfg(feature = "qwen-zip")]
        let zip = n == 2 && self.panel != 0 && self.pitch == 768;
        #[cfg(not(feature = "qwen-zip"))]
        let zip = false;
        #[cfg(feature = "qwen-feed")]
        let values = if GATE && n == 2 && self.rows == 4608 && stride == F && !zip {
            extern "C" {
                fn hal_q_feed(gate: *mut f32, up: *const f32) -> u32;
            }
            assert_eq!(y.len(), 2 * F);
            // This is the completed wide up output. Both gate suffixes
            // have already been multiplied. Keep the full row representation
            // for the main down projection even when the hint is unused.
            let err = unsafe { hal_q_feed(y.as_mut_ptr(), values.as_ptr()) };
            if err != 0 {
                return Err(err);
            }
            &values[..0]
        } else {
            values
        };
        let rows = if zip { 768 } else { self.rows };
        for (i, src) in values.chunks_exact(rows).enumerate() {
            let start = if zip {
                i % 2 * stride + i / 2 * 768
            } else {
                i * stride
            };
            let dst = &mut y[start..start + rows];
            #[cfg(any(feature = "qwen-add-o", feature = "qwen-add-down"))]
            if ADD {
                if !residual::add_checked(src, dst) {
                    return Err(14);
                }
                continue;
            }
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
        #[cfg(feature = "qwen-phases")]
        if let Some(slot) = phases::panel(self.cols, self.rows, GATE) {
            phases::job(n, slot, [start, submitted, prepared, completed, stamp()]);
        }
        Ok(())
    }

    #[cfg(target_os = "none")]
    fn tiles(self, x: &[f32], y: &mut [f32], same: bool, mut during: impl FnMut(usize, usize)) {
        let n = x.len() / self.cols;
        // The 16-input batches still use two equal FFN tiles. An
        // optional single-input job can hold the full 4864-row vector.
        let tile = if self.rows == F {
            if cfg!(feature = "qwen-wide")
                && (n == 1
                    || ((cfg!(feature = "qwen-two") || cfg!(feature = "qwen-guide")) && n == 2))
            {
                F
            } else {
                F / 2
            }
        } else {
            3840
        };
        let mut r = 0;
        while r < self.rows {
            crate::service();
            if usb::cancelled() || failed() {
                return;
            }
            let part = self.rows(r, self.span(r, tile));
            let reuse = cfg!(feature = "qwen-shared") && (r != 0 || same);
            if let Err(e) = part.gpu(x, n, &mut y[r..], self.rows, reuse, || during(r, part.rows)) {
                fail(e);
                return;
            }
            r += part.rows;
        }
    }

    #[cfg(all(target_os = "none", feature = "qwen-fast"))]
    pub fn head(self, x: &[f32], y: &mut [f32]) -> Option<crate::net::Prediction> {
        use crate::net::Prediction;
        if !active() {
            return None;
        }
        const TILE: usize = if cfg!(feature = "qwen-wide-head") {
            15360
        } else {
            3840
        };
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
        let mut r = 0;
        while r < self.rows {
            crate::service();
            if usb::cancelled() || failed() {
                return None;
            }
            let len = self.span(r, TILE);
            #[cfg(feature = "qwen-weave")]
            let len = if r < WOVEN { len.min(WOVEN - r) } else { len };
            let m = self.rows(r, len);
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
            r += len;
        }
        rank(prev, &y[prev..crate::text::PIECES]);
        Some(best)
    }

    #[cfg(all(target_os = "none", feature = "qwen-ping", not(feature = "qwen-rank")))]
    pub(crate) fn double_head(
        self,
        x: &[f32],
        scratch: &mut [f32],
    ) -> Option<[crate::net::Prediction; 2]> {
        use crate::net::Prediction;
        const S: usize = 15360;
        if !active() {
            return None;
        }
        assert!(self.rows == VOCAB && self.cols == D && x.len() == 2 * D && scratch.len() >= 2 * S);
        let mut pair = core::array::from_fn(|_| Prediction {
            best: 0,
            score: f32::NEG_INFINITY,
            second: 0,
            runner: f32::NEG_INFINITY,
        });
        let mut consume = |ptr: *const f32, start: usize, rows: usize| {
            // SAFETY: a successful wait and cache invalidation precede
            // every read. Only the other bank can have an active DMA, and
            // this slice never escapes into a later reuse of the bank.
            let values = unsafe { core::slice::from_raw_parts(ptr, rows * 2) };
            let live = rows.min(crate::text::PIECES - start);
            for (a, p) in pair.iter_mut().enumerate() {
                let row = &values[a * rows..][..rows];
                if row.iter().any(|v| !v.is_finite()) {
                    return false;
                }
                let r = Prediction::ranked(&row[..live]);
                p.insert(start + r.best, r.score);
                p.insert(start + r.second, r.runner);
            }
            true
        };
        let mut prev = None;
        let mut bank = 1;
        let mut r = 0;
        while r < self.rows {
            crate::service();
            if failed() || usb::cancelled() {
                return None;
            }
            let m = self.rows(r, self.span(r, S));
            let mut raw = core::ptr::null();
            let mut finite = true;
            let status =
                m.gpu_op::<false, false>(x, 2, scratch, S, r != 0, Some((bank, &mut raw)), |_| {
                    if let Some((p, start, count)) = prev {
                        finite = consume(p, start, count);
                    }
                });
            if let Err(e) = status {
                fail(e);
                return None;
            }
            if !finite {
                fail(14);
                return None;
            }
            prev = Some((raw, r, m.rows));
            bank = 3 - bank;
            r += m.rows;
        }
        let (p, start, count) = prev?;
        if !consume(p, start, count) {
            fail(14);
            return None;
        }
        Some(pair)
    }
    #[cfg(all(
        target_os = "none",
        feature = "qwen-join",
        not(any(feature = "qwen-ping", feature = "qwen-rank"))
    ))]
    pub(crate) fn double_head(
        self,
        x: &[f32],
        scratch: &mut [f32],
    ) -> Option<[crate::net::Prediction; 2]> {
        use crate::net::Prediction;
        const S: usize = 15360;
        assert!(self.rows == VOCAB && self.cols == D && x.len() == 2 * D && scratch.len() >= 4 * S);
        let mut pair = [0, 1].map(|_| Prediction {
            best: 0,
            score: f32::NEG_INFINITY,
            second: 0,
            runner: f32::NEG_INFINITY,
        });
        let mut consume = |pos: usize, tile: &[f32]| {
            let live = self.span(pos, S).min(crate::text::PIECES - pos);
            for (a, p) in pair.iter_mut().enumerate() {
                let r = Prediction::ranked(&tile[a * S..][..live]);
                p.insert(pos + r.best, r.score);
                p.insert(pos + r.second, r.runner);
            }
        };
        let (mut prev, mut next) = scratch[..4 * S].split_at_mut(2 * S);
        let mut start = 0;
        let mut r = 0;
        while r < self.rows {
            crate::service();
            if failed() || usb::cancelled() {
                return None;
            }
            let m = self.rows(r, self.span(r, S));
            if let Err(e) = m.gpu(x, 2, next, S, r != 0, || {
                if r != 0 {
                    consume(start, prev)
                }
            }) {
                fail(e);
                return None;
            }
            core::mem::swap(&mut prev, &mut next);
            start = r;
            r += m.rows;
        }
        consume(start, prev);
        Some(pair)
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

    // One 768-row job also publishes the raw input for the tail. Each
    // 64-row partial sum uses one or two workers. Add the parts in
    // column order. Unwritten DMA lanes propagate NaNs into the sum.
    #[cfg(all(target_os = "none", feature = "qwen-split"))]
    fn split_tail(self, x: &[f32], y: &mut [f32]) -> Result<(), u32> {
        const _: () = assert!(D == 896 && F == 4864);
        extern "C" {
            fn hal_q_split(tail: *const u8, n: u32, k: u32) -> u32;
        }
        let n = x.len() / self.cols;
        assert!(
            self.panel == 768
                && self.pitch == 768
                && self.rows == D
                && (self.cols == F || self.cols == D)
                && (1..=2).contains(&n)
                && x.len() == n * self.cols
                && y.len() == n * D
        );
        self.rows(0, 768).gpu(x, n, y, D, false, || {})?;
        crate::service();
        if usb::cancelled() {
            return Ok(());
        }
        let base = self.rows(768, 128).codes.as_ptr();
        #[cfg(feature = "qwen-widths")]
        let mut last = unsafe {
            hal_q_count_start();
            stamp()
        };
        let e = unsafe { hal_q_split(base, n as u32, self.cols as u32) };
        #[cfg(feature = "qwen-widths")]
        unsafe {
            let mut c = [0; 15];
            if hal_q_count_stop(c.as_mut_ptr()) != 0 {
                add_width(7, n, &c);
            }
            let now = stamp();
            SPLIT_TIMES[n - 1][0] += now.wrapping_sub(last) as u64;
            last = now;
        }
        if e != 0 {
            return Err(e);
        }
        const ROWS: usize = if cfg!(feature = "qwen-short") {
            384
        } else {
            768
        };
        let p = unsafe { hal_q_output((ROWS * n) as u32) };
        if p.is_null() {
            return Err(13);
        }
        #[cfg(feature = "qwen-widths")]
        unsafe {
            let now = stamp();
            SPLIT_TIMES[n - 1][1] += now.wrapping_sub(last) as u64;
            last = now;
        }
        let data = unsafe { core::slice::from_raw_parts(p, ROWS * n) };
        for (sums, dst) in data.chunks_exact(ROWS).zip(y.chunks_exact_mut(D)) {
            let out = &mut dst[768..];
            #[cfg(feature = "qwen-short")]
            crate::net::sum_three(out, sums);
            #[cfg(not(feature = "qwen-short"))]
            {
                out.copy_from_slice(&sums[..128]);
                for part in sums[128..].chunks_exact(128) {
                    crate::net::combine::<false>(out, part);
                }
            }
            if out.iter().any(|x| !x.is_finite()) {
                return Err(14);
            }
        }
        #[cfg(feature = "qwen-widths")]
        unsafe {
            SPLIT_TIMES[n - 1][2] += stamp().wrapping_sub(last) as u64;
        }
        Ok(())
    }

    #[cfg(all(target_os = "none", feature = "qwen-five"))]
    fn joined_down(self, x: &[f32], y: &mut [f32]) -> Result<(), u32> {
        const _: () = assert!(D == 896 && F == 4864);
        extern "C" {
            fn hal_q_five(codes: *const u8, x: *const f32, n: u32) -> u32;
        }
        let n = x.len() / F;
        assert!(
            self.panel == 768
                && self.pitch == 768
                && self.rows == D
                && self.cols == F
                && (1..=2).contains(&n)
                && x.len() == n * F
                && y.len() == n * D
        );
        let e = unsafe { hal_q_five(self.codes.as_ptr(), x.as_ptr(), n as u32) };
        if e != 0 {
            return Err(e);
        }
        let rows = if cfg!(feature = "qwen-five-mixed") {
            D
        } else {
            960
        };
        let p = unsafe { hal_q_output((rows * n) as u32) };
        if p.is_null() {
            return Err(13);
        }
        let data = unsafe { core::slice::from_raw_parts(p, n * rows) };
        for (got, dst) in data.chunks_exact(rows).zip(y.chunks_exact_mut(D)) {
            if !copy_checked(&got[..D], dst) || got[D..].iter().any(|v| !v.is_finite()) {
                return Err(14);
            }
        }
        Ok(())
    }
    // Only the FFN caller knows that no other submission or modification
    // occurred between up and down. A plain apply never takes this shortcut.
    #[cfg(all(target_os = "none", feature = "qwen-feed"))]
    pub(crate) fn after_gate(self, x: &[f32], y: &mut [f32], fused: bool) {
        if fused && x.len() == 2 * F && active() {
            crate::service();
            if !usb::cancelled() {
                if let Err(e) = self.down_reuse(x, y, true) {
                    fail(e)
                }
            }
        } else {
            self.apply(x, y)
        }
    }

    // Pair layout is valid for this exact projection only. Do not allow
    // a fallback to a scalar matvec, or any reuse of a previous input.
    #[cfg(all(target_os = "none", feature = "qwen-direct-o"))]
    pub(crate) fn direct_o(self, x: &[f32], y: &mut [f32]) {
        assert!(self.rows == D && self.cols == D && self.panel == 768);
        assert!(x.len() == 2 * D && y.len() == 2 * D);
        for (row, len) in [(0, 768), (768, 128)] {
            crate::service();
            if usb::cancelled() || failed() {
                return;
            }
            let r = self
                .rows(row, len)
                .gpu_collect::<false, false, { cfg!(feature = "qwen-add-o") }, true>(
                    x,
                    2,
                    &mut y[row..],
                    D,
                    false,
                    #[cfg(feature = "qwen-ping")]
                    None,
                    |_| {},
                );
            if let Err(e) = r {
                fail(e);
                return;
            }
        }
    }

    pub fn apply(self, x: &[f32], y: &mut [f32]) {
        let n = x.len() / self.cols;
        assert!(n > 0 && n <= BATCH && x.len() == n * self.cols && y.len() == self.rows * n);
        #[cfg(target_os = "none")]
        if active() {
            #[cfg(feature = "qwen-fold-o")]
            if self.rows == D && self.cols == D && self.panel == 768 && n == 2 {
                crate::service();
                if !usb::cancelled() {
                    if let Err(e) = self.staged_o(x, y) {
                        fail(e)
                    }
                }
                return;
            }
            #[cfg(all(feature = "qwen-row-stage", not(feature = "qwen-row-up")))]
            if self.rows == D && self.cols == F && n <= 2 {
                crate::service();
                if !usb::cancelled() {
                    if let Err(e) = self.staged_down(x, y) {
                        fail(e)
                    }
                }
                return;
            }
            #[cfg(feature = "qwen-split")]
            if self.rows == D
                && (!cfg!(feature = "qwen-short2") || n == 2)
                && n <= 2
                && (self.cols == F || (cfg!(feature = "qwen-split-o") && self.cols == D))
            {
                crate::service();
                if !usb::cancelled() {
                    if let Err(e) = self.split_tail(x, y) {
                        fail(e)
                    }
                }
                return;
            }
            #[cfg(feature = "qwen-five")]
            if self.rows == D && self.cols == F && n <= 2 {
                crate::service();
                if !usb::cancelled() {
                    if let Err(e) = self.joined_down(x, y) {
                        fail(e)
                    }
                }
                return;
            }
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
        #[cfg(all(
            target_os = "none",
            any(feature = "qwen-cross", feature = "qwen-paired-ff")
        ))]
        if active() && (x.len() == D || x.len() == 2 * D || three(x.len() / D)) {
            if let Err(e) = self.joint_ff(up, x, gate, out) {
                fail(e);
            }
            return true;
        }
        self.apply(x, gate);
        #[cfg(target_os = "none")]
        if failed() || usb::cancelled() {
            return false;
        }
        #[cfg(all(target_os = "none", feature = "qwen-fast"))]
        if active() {
            let len = if cfg!(feature = "qwen-wide")
                && (x.len() == D
                    || ((cfg!(feature = "qwen-two") || cfg!(feature = "qwen-guide"))
                        && x.len() == 2 * D))
            {
                F
            } else {
                F / 2
            };
            let mut start = 0;
            while start < F {
                let len = up.span(start, len);
                crate::service();
                if usb::cancelled() {
                    break;
                }
                if let Err(e) = up.rows(start, len).gpu_op::<true, false>(
                    x,
                    x.len() / D,
                    &mut gate[start..],
                    F,
                    true,
                    #[cfg(feature = "qwen-ping")]
                    None,
                    |_| {},
                ) {
                    fail(e);
                    break;
                }
                start += len;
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

// A prefill job in the wide layout checks 1,536 instead of 2,304 rows.
// Also sample an odd lane in every second vector of a full such job,
// retaining 13,472 checks. A tail inherits the original matrix pitch, so
// only the live row count and the bounds of this worker are authoritative.
#[cfg(any(target_os = "none", test))]
fn check_rows(rows: usize, first: usize, last: usize) -> impl Iterator<Item = usize> {
    let samples = (first..=last).step_by(16).map(|v| v + ((v / 16) % 16));
    #[cfg(feature = "qwen-row-wide")]
    let samples = samples.chain(
        (first..=last)
            .step_by(32)
            .filter(move |_| rows == 1536)
            .map(|v| v + 7),
    );
    #[cfg(not(feature = "qwen-row-wide"))]
    let _ = rows;
    samples.chain([first, last])
}

fn jobs(rows: usize) -> Jobs {
    let max_rows = if cfg!(feature = "qwen-wide") {
        15360
    } else {
        4096
    };
    assert!(rows.is_multiple_of(128) && rows > 0 && rows <= max_rows);
    let n = rows / 16;
    let k = n.min(12);
    let mut j = Jobs {
        count: k as u32,
        bundles: [0; 12],
        reuse_input: 0,
        #[cfg(feature = "qwen-plane")]
        panel: 0,
        #[cfg(feature = "qwen-ping")]
        bank: 0,
        #[cfg(feature = "qwen-direct-o")]
        direct_o: 0,
    };
    for i in 0..k {
        j.bundles[i] = (n / k + usize::from(i < n % k)) as u32
    }
    j
}

#[cfg(all(
    target_os = "none",
    any(feature = "qwen-add-o", feature = "qwen-add-down")
))]
#[path = "residual.rs"]
mod residual;

#[cfg(all(feature = "qwen-counters", target_os = "none"))]
pub(crate) static mut COUNTS: [u64; 26] = [0; 26];

#[cfg(all(feature = "qwen-scan", target_os = "none"))]
#[path = "scan.rs"]
pub(crate) mod scan;
#[cfg(all(feature = "qwen-shapes", target_os = "none"))]
pub(crate) static mut SHAPES: [[u64; 8]; 10] = [[0; 8]; 10];

#[cfg(all(feature = "qwen-widths", feature = "qwen-split", target_os = "none"))]
pub(crate) static mut SPLIT_TIMES: [[u64; 3]; 2] = [[0; 3]; 2];

// Optional diagnostic only. Separate decode calls by true column count.
// Includes time between device completion and the ARM observing it.
#[cfg(all(feature = "qwen-widths", target_os = "none"))]
pub(crate) static mut WIDTHS: [[[u64; 10]; 12]; 2] = [[[0; 10]; 12]; 2];

#[cfg(all(feature = "qwen-bus", target_os = "none"))]
#[path = "bus.rs"]
pub(crate) mod bus;

#[cfg(all(feature = "qwen-widths", target_os = "none"))]
unsafe fn add_width(slot: usize, n: usize, c: &[u32; 15]) {
    if !(1..=2).contains(&n) {
        return;
    }
    #[cfg(feature = "qwen-bus")]
    if slot == 3 {
        bus::finish(n, hal_q_min_us(), hal_q_max_us(), c);
    }
    for (idx, val) in [
        1,
        hal_q_min_us(),
        hal_q_max_us(),
        c[0],
        c[1],
        c[6],
        c[9],
        c[11],
        c[5],
        c[12],
    ]
    .into_iter()
    .enumerate()
    {
        WIDTHS[n - 1][slot][idx] += val as u64;
    }
}

#[cfg(all(feature = "qwen-counters", target_os = "none"))]
#[path = "pmu.rs"]
pub(crate) mod pmu;

#[cfg(all(
    any(feature = "qwen-counters", feature = "qwen-phases"),
    target_os = "none"
))]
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
pub(crate) fn active() -> bool {
    unsafe { RUN_GPU }
}
#[cfg(target_os = "none")]
pub(crate) fn fail(code: u32) {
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
    #[cfg(feature = "qwen-factors")]
    factors::enable(false);
    #[cfg(feature = "qwen-packed8")]
    packed::enable(false);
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
                p.0[base + 1024 + j % 4] = if cfg!(feature = "qwen-half") {
                    // Packed +1, -1. Both residual words equal 0x7000.
                    (if j < 32 { 0xbc00_3c00u32 } else { 0x7000_7000 }).to_le_bytes()[j % 4]
                } else {
                    scale.to_le_bytes()[j % 4]
                };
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
pub fn check(
    file: &[u8],
    out: &mut impl Write,
    #[cfg(feature = "qwen-rescue")] index: &mut hot::Index,
) -> Result<(), &'static str> {
    // A second QCHECK (also after a cancelled request) starts in FP32.
    #[cfg(feature = "qwen-factors")]
    factors::enable(false);
    #[cfg(feature = "qwen-packed8")]
    packed::enable(false);
    unsafe {
        VERIFIED = false;
        RUN_GPU = false;
        FAULT = 0
    }
    #[cfg(feature = "qwen-vgate")]
    if !crate::net::check_gate() {
        fail(15);
        return Err("arm-gate");
    }
    #[cfg(feature = "qwen-early-mul")]
    {
        extern "C" {
            fn qw_mul_checked(src: *const f32, dst: *mut f32, n: usize) -> usize;
        }
        for bit in [0x7f800000, 0xff800000, 0x7fc00000, 0xffffffff] {
            for lane in 0..16 {
                let mut a = [2f32; 16];
                let mut b = [3f32; 16];
                a[lane] = f32::from_bits(bit);
                let left = unsafe { qw_mul_checked(a.as_ptr(), b.as_mut_ptr(), 16) };
                let done = lane / 8 * 8;
                if left != 16 - done
                    || b[..done].iter().any(|&v| v != 6.)
                    || b[done..].iter().any(|&v| v != 3.)
                {
                    fail(14);
                    return Err("arm-mul");
                }
            }
        }
    }
    let e = unsafe { hal_q_init() };
    if e != 0 {
        fail(e);
        diagnostic(out);
        return Err("gpu-init");
    }
    #[cfg(feature = "qwen-imul")]
    {
        extern "C" {
            fn hal_q_imul() -> u32;
        }
        let err = unsafe { hal_q_imul() };
        if err != 0 {
            fail(err);
            return Err("gpu-mul24");
        }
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
        (gate.rows(0, gate.span(0, F / 2)), 3),
        (
            up.rows(up.span(0, F / 2), up.span(up.span(0, F / 2), F / 2)),
            4,
        ),
        (down.rows(0, down.span(0, D)), 1),
        (down.rows(0, down.span(0, D)), 2),
        (down.rows(0, down.span(0, D)), 16),
        #[cfg(feature = "qwen-plane")]
        (down.rows(768, 128), 2),
        #[cfg(feature = "qwen-plane")]
        (up.rows(4608, 256), 1),
        #[cfg(feature = "qwen-plane")]
        (embed.rows(0, 3840), 2),
        (qkv, 15),
        (embed.rows(0, 3840), 1),
        (embed.rows(VOCAB - 2176, 2176), 1),
        #[cfg(any(feature = "qwen-six", feature = "qwen-three"))]
        (gate.rows(0, 1152), 1),
        #[cfg(any(feature = "qwen-six", feature = "qwen-three"))]
        (gate.rows(2304, 1152), 2),
        #[cfg(any(feature = "qwen-six", feature = "qwen-three"))]
        (up.rows(1152, 1152), 16),
    ] {
        crate::service();
        if usb::cancelled() {
            return Err("dropped");
        }
        #[cfg(feature = "qwen-plane-o")]
        let split = m.cols == D && m.rows == D;
        #[cfg(not(feature = "qwen-plane-o"))]
        let split = false;
        let input = &x[..m.cols * n];
        let submitted = if split {
            m.rows(0, 768)
                .gpu(input, n, &mut y, m.rows, false, || {})
                .and_then(|()| {
                    m.rows(768, 128)
                        .gpu(input, n, &mut y[768..], m.rows, true, || {})
                })
        } else {
            m.gpu(input, n, &mut y, m.rows, false, || {})
        };
        if let Err(e) = submitted {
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
            for row in check_rows(m.rows, first, last) {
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
    #[cfg(any(feature = "qwen-cross", feature = "qwen-paired-ff"))]
    if let Err(e) = gate.check_joint(up, &x, &mut y, &mut worst) {
        fail(e);
        return Err("gpu-joint");
    }
    #[cfg(feature = "qwen-solo")]
    if let Err(e) = down.check_solo_down(&x[..F], &mut y) {
        fail(e);
        return Err("gpu-solo-down");
    }
    #[cfg(any(feature = "qwen-chain-down", feature = "qwen-prefix"))]
    if let Err(e) = down.check_chain_down(&x[..2 * F], &mut y) {
        fail(e);
        return Err("gpu-chain-down");
    }
    #[cfg(feature = "qwen-row-spill")]
    if let Err(e) = down.check_spill(&x[..2 * F], &mut y[..2 * D]) {
        fail(e);
        return Err("gpu-spill");
    }
    #[cfg(feature = "qwen-split")]
    for m in [down, o] {
        if m.cols == D && !cfg!(feature = "qwen-split-o") {
            continue;
        }
        for n in [1, 2] {
            if let Err(e) = m.split_tail(&x[..m.cols * n], &mut y[..D * n]) {
                fail(e);
                return Err("gpu-split");
            }
            for col in 0..n {
                for row in 768..D {
                    let want = m.dot(row, &x[col * m.cols..][..m.cols]);
                    let got = y[col * D + row];
                    let diff = (want - got).abs() / (1. + want.abs());
                    if !diff.is_finite() || diff > 0.0002 {
                        let _ = write!(
                            out,
                            "FAULT split k={} n={n} col={col} row={row} want={:08x} got={:08x}\r\n",
                            m.cols,
                            want.to_bits(),
                            got.to_bits()
                        );
                        fail(15);
                        return Err("gpu-split-mismatch");
                    }
                    worst = worst.max(diff);
                }
            }
        }
    }
    #[cfg(feature = "qwen-five")]
    for n in [1, 2] {
        if let Err(e) = down.joined_down(&x[..F * n], &mut y[..D * n]) {
            fail(e);
            return Err("gpu-down");
        }
        for col in 0..n {
            for row in (0..D).step_by(16).chain([767, 831, 895]) {
                let want = down.dot(row, &x[col * F..][..F]);
                let got = y[col * D + row];
                let diff = (want - got).abs() / (1. + want.abs());
                if !diff.is_finite() || diff > 0.0002 {
                    let _ = write!(
                        out,
                        "FAULT joined-down n={n} col={col} row={row} want={:08x} got={:08x}\r\n",
                        want.to_bits(),
                        got.to_bits()
                    );
                    fail(15);
                    return Err("gpu-down-mismatch");
                }
            }
        }
    }
    #[cfg(feature = "qwen-rank")]
    if let Err(e) = embed
        .check_rank::<1>(&x, &mut y)
        .and_then(|_| embed.check_rank::<2>(&x, &mut y))
    {
        fail(e);
        return Err("gpu-rank");
    }
    #[cfg(feature = "qwen-rescue")]
    if let Err(e) = index.search.init(embed, &index.fixed, &mut y) {
        fail(e);
        let _ = write!(
            out,
            "FAULT search qpu={e} mismatches={} err={:08x}\r\n",
            index.search.test[0], index.search.test[1]
        );
        return Err("gpu-search");
    }
    #[cfg(feature = "qwen-packed8")]
    {
        packed::enable(true);
        let r = packed::check(gate, up, down, &x, &mut y, &mut worst);
        packed::enable(false);
        if let Err(e) = r {
            fail(e);
            let _ = write!(out, "FAULT integer qpu={e}\r\n");
            return Err("gpu-integer");
        }
    }
    #[cfg(feature = "qwen-factors")]
    if let Err(e) = factors::check(file, down, &x, &mut y, &mut worst) {
        fail(e);
        let _ = write!(out, "FAULT factors qpu={e}\r\n");
        return Err("gpu-factors");
    }
    unsafe { VERIFIED = true }
    #[cfg(feature = "qwen-scan")]
    scan::measure(embed.rows(0, 3840), down.rows(0, 768), &x, &mut y)?;
    #[cfg(feature = "qwen-online")]
    crate::net::online::check(out)?;
    let _ = write!(out, "QPASS {count} {:08x}\r\n", worst.to_bits());
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn self_test_samples_stay_in_each_job() {
        for rows in [128, 256, 768, D, D + 2 * KV, 1536, 2304, 3840, 4096] {
            let j = jobs(rows);
            let mut first = 0;
            let mut count = 0;
            for &vectors in &j.bundles[..j.count as usize] {
                let last = first + vectors as usize * 16 - 1;
                for r in check_rows(rows, first, last) {
                    assert!((first..=last).contains(&r) && r < rows);
                    count += 1;
                }
                first = last + 1;
            }
            let extra = usize::from(cfg!(feature = "qwen-row-wide") && rows == 1536) * 48;
            assert_eq!(count, rows / 16 + 2 * j.count as usize + extra);
        }
    }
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

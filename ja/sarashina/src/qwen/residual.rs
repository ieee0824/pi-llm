//! Receive completed O or down rows directly into the residual.
//! ARM addition has the same operand order and FPSCR as vector::combine.
use super::{active, fail, failed, usb, Matrix, D, F};

core::arch::global_asm!(
    r#"
    .text
    .arm
    .fpu vfp
    .balign 32
    .global qw_add_checked
    .type qw_add_checked, %function
qw_add_checked:
    push {{r4-r10,lr}}
    vpush {{d8-d11}}
    vmrs lr,fpscr
    orr r3,lr,#0x70000
    vmsr fpscr,r3
    mov r12,#0xff000000
2:
    cmp r2,#{ahead}
    bls 4f
    pld [r0,#{distance}]
    pld [r1,#{distance}]
4:
    ldmia r0,{{r3-r10}}
    vldmia r1,{{s16-s23}}
    vldmia r0!,{{s8-s15}}
    vadd.f32 s16,s16,s8
    cmp r12,r3,lsl #1
    cmphi r12,r4,lsl #1
    cmphi r12,r5,lsl #1
    cmphi r12,r6,lsl #1
    cmphi r12,r7,lsl #1
    cmphi r12,r8,lsl #1
    cmphi r12,r9,lsl #1
    cmphi r12,r10,lsl #1
    bls 3f
    vstmia r1!,{{s16-s23}}
    subs r2,r2,#8
    bne 2b
3:
    vmsr fpscr,lr
    vpop {{d8-d11}}
    mov r0,r2
    pop {{r4-r10,pc}}
    .size qw_add_checked,.-qw_add_checked
"#,
    distance = const if cfg!(feature="qwen-add-near") {96} else {128},
    ahead = const if cfg!(feature="qwen-add-near") {24} else {32},
);
pub(super) fn add_checked(src: &[f32], dst: &mut [f32]) -> bool {
    unsafe extern "C" {
        fn qw_add_checked(src: *const f32, dst: *mut f32, len: usize) -> usize;
    }
    assert!(!src.is_empty() && src.len() == dst.len() && src.len() % 8 == 0);
    // SAFETY: disjoint, aligned slices, consumed eight floats at a time.
    // A non-finite source rejects the result. The current block is not stored.
    unsafe { qw_add_checked(src.as_ptr(), dst.as_mut_ptr(), src.len()) == 0 }
}

impl Matrix<'_> {
    // Return true when the caller must not add the projection again.
    // On cancellation or failure, the entire forward pass is discarded.
    pub(crate) fn add_projection(self, x: &[f32], residual: &mut [f32], fed: bool) -> bool {
        if !active() || self.rows != D || self.panel != 768 || self.pitch != 768 {
            return false;
        }
        let n = x.len() / self.cols;
        if !(1..=2).contains(&n) {
            return false;
        }
        let down = self.cols == F;
        if down {
            if !cfg!(feature = "qwen-add-down")
                || cfg!(feature = "qwen-row-up")
                || (n == 2 && cfg!(feature = "qwen-row-spill"))
            {
                return false;
            }
        } else if self.cols != D
            || !cfg!(feature = "qwen-add-o")
            || (n == 2 && cfg!(feature = "qwen-fold-o"))
        {
            return false;
        }
        assert_eq!(x.len(), n * self.cols);
        assert_eq!(residual.len(), n * D);
        // These kernels publish an entire down result in a single DMA
        // buffer. Keep their input reuse and output order unchanged.
        #[cfg(all(feature = "qwen-add-down", feature = "qwen-solo"))]
        if down && n == 1 {
            return receive_down(|| self.solo_down::<true>(x, residual));
        }
        #[cfg(all(
            feature = "qwen-add-down",
            any(feature = "qwen-prefix", feature = "qwen-chain-down")
        ))]
        if down && n == 2 {
            return receive_down(|| self.chain_down::<true>(x, residual, fed));
        }
        // Preserve the original tile order. Down starts with its raw tail
        // so that the main input can be staged by the ARM during the job.
        let order = if down {
            [(768, D - 768), (0, 768)]
        } else {
            [(0, 768), (768, D - 768)]
        };
        for (i, (start, rows)) in order.into_iter().enumerate() {
            crate::service();
            if usb::cancelled() || failed() {
                break;
            }
            let reuse = i != 0 || (down && fed && cfg!(feature = "qwen-feed") && n == 2);
            let r = self
                .rows(start, rows)
                .gpu_collect::<false, false, true, false>(
                    x,
                    n,
                    &mut residual[start..],
                    D,
                    reuse,
                    #[cfg(feature = "qwen-ping")]
                    None,
                    |_| {
                        if down && i == 0 {
                            unsafe extern "C" {
                                fn hal_q_stage_down(x: *const f32, n: u32);
                            }
                            // SAFETY: input is immutable until wait, just as in down_reuse.
                            unsafe { hal_q_stage_down(x.as_ptr(), n as u32) }
                        }
                    },
                );
            if let Err(e) = r {
                fail(e);
                break;
            }
        }
        true
    }
}

#[cfg(all(
    feature = "qwen-add-down",
    any(
        feature = "qwen-solo",
        feature = "qwen-prefix",
        feature = "qwen-chain-down"
    )
))]
fn receive_down(run: impl FnOnce() -> Result<(), u32>) -> bool {
    crate::service();
    if !usb::cancelled() && !failed() {
        if let Err(code) = run() {
            fail(code);
        }
    }
    // On failure the caller drops the whole pass. Do not try another
    // projection with a partially accumulated destination.
    true
}

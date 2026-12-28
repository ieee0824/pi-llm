//! Exact AVX2 8-row QW41 kernels. The emitter fixes register assignment and
//! instruction order. Each entry reads groups of 32 columns in increasing
//! order and writes to a private temporary. No atomics inside the dot loop.
use super::Input;
use crate::panel::Port;
use core::mem::{offset_of, size_of};

const _: () = {
    assert!(size_of::<Input>() == 72);
    assert!(offset_of!(Input, pairs) == 0);
    assert!(offset_of!(Input, correction) == 64);
    assert!(offset_of!(Input, factor) == 68);
};

const BYTE_CONSTANTS: [u32; 4] = [0x0f0f0f0f, 0x80008000, 0x00010001, 0x01000100];
const SWAP: [u8; 16] = [1, 0, 3, 2, 5, 4, 7, 6, 9, 8, 11, 10, 13, 12, 15, 14];
include!(concat!(env!("OUT_DIR"), "/avx2_ports.rs"));

type Dot = unsafe fn(*const u8, *const Input, usize, *mut f32);

// SAFETY: called only after this CPU has entered the AVX2 state guard.
#[target_feature(enable = "avx2")]
pub(super) unsafe fn compute<const N: usize>(
    variant: Port,
    w: &[u8],
    x: &[Input],
    groups: usize,
) -> [[f32; 8]; N] {
    let stride = if variant == Port::Expanded { 288 } else { 160 };
    assert!(groups > 0 && groups == w.len() / stride && w.len() % stride == 0);
    assert_eq!(x.len(), N * groups);
    let functions: [Dot; 3] = match variant {
        Port::Stock => unreachable!(),
        Port::Gpr => [gpr1, gpr2, gpr4],
        Port::Direct => [direct1, direct2, direct4],
        Port::Pipe => [pipe1, pipe2, pipe4],
        Port::Shuffle => [shuffle1, shuffle2, shuffle4],
        // 4 FP accumulators + 12 integer chains would leave no registers
        // for masks or weights. Use the staged 4-position kernel here.
        Port::Fold => [fold1, fold2, pipe4],
        Port::Split => [split1, split2, split4],
        Port::Mix => [fold1, fold2, shuffle4],
        Port::SplitOne => [split1, fold2, shuffle4],
        Port::Expanded => [expanded1, expanded2, expanded4],
        _ => unreachable!("VNNI has its own dispatch and CPU guard"),
    };
    let index = match N {
        1 => 0,
        2 => 1,
        4 => 2,
        _ => unreachable!(),
    };
    let mut result = [[0f32; 8]; N];
    // SAFETY: w holds exactly groups complete panels of the selected format.
    // Each x pointer spans a distinct groups-long slice of repr(C) Inputs.
    // All AVX2 loads/stores are unaligned. The function writes N * 8 f32s
    // into this private array, declares all YMM clobbers and calls no EFI.
    unsafe { functions[index](w.as_ptr(), x.as_ptr(), groups, result.as_mut_ptr().cast()) };
    result
}

//! Consecutive SiLU blocks, optionally read from the completed GPU bank.
use super::gate8;

const C: [f32; 11] = [
    -core::f32::consts::LOG2_E,
    12583039.,
    0.6933594,
    0.00021219444,
    1. / 5040.,
    1. / 720.,
    1. / 120.,
    1. / 24.,
    1. / 6.,
    0.5,
    1.,
];
core::arch::global_asm!(include_str!("gate_run.S"), options(raw));

unsafe extern "C" {
    fn qw_gate_run(src: *const f32, dst: *mut f32, n: usize, coef: *const f32) -> usize;
}

// src=None means in-place. Neither separate Rust references to one
// slice nor references to incomplete/overwritten DMA rows are allowed.
pub(crate) fn process(src: Option<&[f32]>, dst: &mut [f32]) -> bool {
    assert!(dst.len() % 8 == 0 && src.is_none_or(|x| x.len() == dst.len()));
    let mut pos = 0;
    while pos < dst.len() {
        let rem = dst.len() - pos;
        let out = dst[pos..].as_mut_ptr();
        let input = src.map_or(out.cast_const(), |s| s[pos..].as_ptr());
        // SAFETY: the two slices are either identical or disjoint and
        // contain the same positive multiple of eight remaining values.
        let left = unsafe { qw_gate_run(input, out, rem, C.as_ptr()) };
        if left == 0 {
            break;
        }
        assert!(left <= rem && left % 8 == 0);
        pos += rem - left;
        let block: &mut [f32; 8] = (&mut dst[pos..pos + 8]).try_into().unwrap();
        if let Some(s) = src {
            let raw = &s[pos..pos + 8];
            if raw.iter().any(|v| !v.is_finite()) {
                return false;
            }
            block.copy_from_slice(raw);
        }
        gate8(block);
        pos += 8;
    }
    true
}

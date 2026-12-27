//! Diagnostic gate and checksum jobs. Extra results never enter inference.
use super::{
    hal_q_count_start, hal_q_count_stop, hal_q_max_us, hal_q_min_us, hal_q_output,
    hal_q_submit_direct, hal_q_wait, Jobs,
};
const ROWS: usize = 4608;
const COLS: usize = 896;
const LINES: usize = 3360;
const JOBS: usize = 24 * 16;
const STEPS: [u32; 8] = [0, 12, 4, 1, 0, 6, 3, 2];
type Summary = [[u64; 13]; 16];
static mut SUMMARY: Summary = [[0; 13]; 16];
static mut SEEN: [usize; 2] = [JOBS; 2];
static mut DATA: [u32; ROWS * 2] = [0; ROWS * 2];
extern "C" {
    fn hal_q_sweep(codes: *const u8, step: u32) -> u32;
}
pub(crate) fn reset(enable: bool) {
    unsafe {
        SUMMARY = [[0; 13]; 16];
        SEEN = [if enable { 0 } else { JOBS }; 2];
    }
}
pub(crate) fn take() -> Summary {
    unsafe {
        SEEN = [JOBS; 2];
        SUMMARY
    }
}

// Traverse in physical address order. Assign each consecutive group
// of 16 words to its checksum, irrespective of QPU scheduling.
// SAFETY: p is word-aligned and the job descriptor passed the C range
// check for all 12 * LINES * 64 bytes. out has 192 valid words.
unsafe fn check(p: *const u8, step: usize, out: *const f32) -> u64 {
    let mut expected = [0u32; 192];
    let mut x = p.cast::<u32>();
    for group in (0..12).step_by(step) {
        for line in 0..LINES {
            for i in group..group + step {
                for j in 0..16 {
                    expected[16 * i + j] ^= x.add(j).read();
                }
                x = x.add(16);
            }
            if line % 128 == 127 {
                crate::service();
            }
        }
    }
    let mut mismatch = 0;
    for (i, word) in expected.into_iter().enumerate() {
        mismatch += (word != out.cast::<u32>().add(i).read()) as u64;
    }
    mismatch
}

// SAFETY: private build calls only on a gate with a complete 4,608 x
// 896 immutable tensor. The caller owns the queue until normal submission.
pub(super) unsafe fn measure(
    n: usize,
    p: *const u8,
    scales: *const f32,
    x: *const f32,
    jobs: &Jobs,
) -> Result<Option<usize>, u32> {
    if !(1..=2).contains(&n) {
        return Ok(None);
    }
    let t = SEEN[n - 1];
    if t >= JOBS {
        return Ok(None);
    }
    SEEN[n - 1] += 1;
    let mode = (t % 24 + t / 24) % 8;
    let index = (n - 1) * 8 + mode;
    let step = STEPS[mode];
    hal_q_count_start();
    let submitted = if step == 0 {
        hal_q_submit_direct(
            p,
            p,
            (ROWS * COLS / 2) as u32,
            scales,
            x,
            ROWS as u32,
            COLS as u32,
            32,
            n as u32,
            COLS as u32,
            jobs,
        )
    } else {
        hal_q_sweep(p, step)
    };
    if submitted != 0 {
        return Err(submitted);
    }
    let err = hal_q_wait();
    if err != 0 {
        return Err(err);
    }
    let mut c = [0u32; 15];
    if hal_q_count_stop(c.as_mut_ptr()) == 0 {
        return Err(12);
    }
    let a = [
        1,
        hal_q_min_us(),
        hal_q_max_us(),
        c[0],
        c[1],
        c[2],
        c[3],
        c[4],
        c[5],
        c[9],
        c[11],
    ];
    for (j, x) in a.into_iter().enumerate() {
        SUMMARY[index][j] += x as u64;
    }
    let words = if step == 0 { ROWS * n } else { 192 };
    let ptr = hal_q_output(words as u32);
    if ptr.is_null() {
        return Err(13);
    }
    if step != 0 {
        SUMMARY[index][11] += 192;
        SUMMARY[index][12] += check(p, step as usize, ptr);
        return Ok(None);
    }
    core::ptr::copy_nonoverlapping(
        ptr.cast::<u32>(),
        core::ptr::addr_of_mut!(DATA).cast::<u32>(),
        words,
    );
    Ok(Some(index))
}

// SAFETY: called on the unmodified gate prior to using its result buffer.
pub(super) unsafe fn compare(index: usize, n: usize, original: *const f32) {
    let mut mismatch = 0;
    for i in 0..ROWS * n {
        let a = original.add(i).read();
        mismatch += (a.to_bits() != DATA[i] || !a.is_finite()) as u64;
    }
    SUMMARY[index][11] += (ROWS * n) as u64;
    SUMMARY[index][12] += mismatch;
}

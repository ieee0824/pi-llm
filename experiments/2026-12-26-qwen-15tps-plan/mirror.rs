//! Isolated cache diagnostic. No diagnostic output is given to the network.
//! For a probe every worker uses a possibly shared, valid input address,
//! with private output addresses. The ordinary unmodified job follows.
use super::{
    hal_q_count_start, hal_q_count_stop, hal_q_max_us, hal_q_min_us, hal_q_output,
    hal_q_submit_direct, hal_q_wait, Jobs,
};

const ROWS: usize = 4608;
const COLS: usize = 896;
const JOBS: usize = 24 * 16;
type Summary = [[u64; 13]; 16];
static mut SUMMARY: Summary = [[0; 13]; 16];
static mut SEEN: [usize; 2] = [JOBS; 2];
static mut RESULT: [u32; ROWS * 2] = [0; ROWS * 2];

extern "C" {
    fn hal_q_mirror(src: *const u32) -> u32;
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

fn worker(mode: usize, i: usize) -> usize {
    match mode {
        0 | 4 => i,
        1 => i % 6,
        2 => i % 4,
        3 => i % 3,
        5 => i % 2,
        6 => 0,
        7 => i / 4,
        _ => unreachable!(),
    }
}

// SAFETY: Called from gpu_collect for a checked, ordinary width 1/2
// gate. No QPU is running. No pointer to the result bank is live.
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
    let map: [u32; 12] = core::array::from_fn(|i| worker(mode, i) as u32);
    if hal_q_mirror(map.as_ptr()) != 0 {
        return Err(12);
    }
    hal_q_count_start();
    let submitted = hal_q_submit_direct(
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
    );
    let uncleared = hal_q_mirror(core::ptr::null());
    if submitted != 0 {
        return Err(submitted);
    }
    let err = hal_q_wait();
    if err != 0 {
        return Err(err);
    }
    let mut c = [0u32; 15];
    if uncleared != 0 || hal_q_count_stop(c.as_mut_ptr()) == 0 {
        return Err(12);
    }
    let ptr = hal_q_output((ROWS * n) as u32);
    if ptr.is_null() {
        return Err(13);
    }
    core::ptr::copy_nonoverlapping(
        ptr.cast::<u32>(),
        core::ptr::addr_of_mut!(RESULT).cast::<u32>(),
        ROWS * n,
    );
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
    Ok(Some(index))
}

// SAFETY: Immediately after the genuine job, before any activation or
// overwriting of the output bank. Read each 192-row stripe separately.
pub(super) unsafe fn compare(index: usize, n: usize, original: *const f32) {
    let mut mismatch = 0;
    for base in (0..ROWS * n).step_by(192) {
        for i in 0..12 {
            let src = base + worker(index % 8, i) * 16;
            for j in 0..16 {
                let expected = original.add(src + j).read().to_bits();
                let actual = RESULT[base + i * 16 + j];
                mismatch += (expected != actual || !f32::from_bits(actual).is_finite()) as u64;
            }
        }
    }
    SUMMARY[index][11] += (ROWS * n) as u64;
    SUMMARY[index][12] += mismatch;
}

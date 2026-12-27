//! ARM traffic injection for the full-width gate during decode only.
//! No MMU, bus priority, clock or QPU program changes. Single-threaded HAL.
//! The counters are independent of the response and not a speed preset.
use super::stamp;

const WORDS: usize = 65536 / 4;
#[repr(align(64))]
struct Payload([u32; WORDS]);
const fn pattern() -> Payload {
    let mut data = Payload([0; WORDS]);
    let mut i = 0;
    while i < WORDS {
        data.0[i] = (i + 1) as u32;
        i += 1;
    }
    data
}
static DATA: Payload = pattern();

core::arch::global_asm!(
    r#"
    .section .text.qw_read_lines,"ax",%progbits
    .arm
    .balign 32
    .global qw_read_lines
    .type qw_read_lines,%function
qw_read_lines:
    push {r4-r12,lr}
    mov r12,#0
    mov r3,#0
1:
    add lr,r0,r12
    ldmia lr,{r4-r11}
    add r12,r12,#32
    and r12,r12,r1
    add r3,r3,r4
    subs r2,r2,#1
    bne 1b
    mov r0,r3
    pop {r4-r12,pc}
    .size qw_read_lines,.-qw_read_lines
"#,
    options(raw)
);

extern "C" {
    fn qw_read_lines(data: *const u32, mask: u32, count: u32) -> u32;
    fn hal_q_bus_busy() -> u32;
}

type Stats = [[u64; 14]; 12];
static mut STATS: Stats = [[0; 14]; 12];
static mut SEEN: [usize; 2] = [0; 2];
static mut ACTIVE: bool = false;
static mut PENDING: Option<(usize, u32, u32, u32)> = None;

pub(crate) fn reset(on: bool) {
    // One bare-metal request at a time. Reset after prefill, including
    // before the first decode call following any prefix-cache hit.
    unsafe {
        ACTIVE = on;
        PENDING = None;
        SEEN = [0; 2];
        STATS = [[0; 14]; 12];
    }
}

pub(crate) fn take() -> Stats {
    unsafe {
        ACTIVE = false;
        STATS
    }
}

pub(crate) fn inject(n: usize) {
    if !unsafe { ACTIVE } || !(1..=2).contains(&n) {
        return;
    }
    // Each group of six layers contains a quiet, hot and streaming
    // comparison at each size. Rotate on every forward of that width.
    let t = unsafe { SEEN[n - 1] };
    let kind = (t % 24 + t / 24) % 6;
    let count = if kind < 3 { 512u32 } else { 2048u32 };
    let size = if kind % 3 == 1 { 1024 } else { count * 32 };
    let begin = stamp();
    let sum = if kind % 3 == 0 {
        0
    } else {
        // SAFETY: 32-byte aligned addresses in DATA. Both accesses use
        // the same loop and instruction count. Only the wrap mask varies.
        unsafe { qw_read_lines(DATA.0.as_ptr(), size - 1, count) }
    };
    let duration = stamp().wrapping_sub(begin);
    let late = unsafe { (hal_q_bus_busy() != 1) as u32 };
    let expected = if kind % 3 == 0 {
        0
    } else {
        count * (1 + 4 * (size / 32 - 1))
    };
    unsafe {
        let previous = PENDING;
        let invalid = (sum != expected || previous.is_some()) as u32;
        PENDING = Some(((n - 1) * 6 + kind, duration, late, invalid));
        SEEN[n - 1] += 1;
    }
}

pub(crate) fn finish(n: usize, lo: u32, hi: u32, c: &[u32; 15]) {
    if !unsafe { ACTIVE } {
        return;
    }
    // A missing or extra job also disagrees with the independent WIDTHS
    // sample counts checked by the host for every answer.
    let Some((index, cpu, late, bad)) = (unsafe { PENDING }) else {
        return;
    };
    unsafe { PENDING = None };
    let row = [
        1,
        lo,
        hi,
        c[0],
        c[1],
        c[3],
        c[4],
        c[5],
        cpu,
        late,
        bad + ((index / 6 + 1 != n) as u32),
        c[11],
        c[9],
        c[2],
    ];
    for (i, v) in row.into_iter().enumerate() {
        unsafe {
            STATS[index][i] += v as u64;
        }
    }
}

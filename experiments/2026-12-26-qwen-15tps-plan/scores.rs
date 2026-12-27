//! Isolated on-device ABI fixture for the two shortlist CPU scans.
#![no_std]
#![no_main]
mod scores;
struct Prediction {
    best: usize,
    second: usize,
    score: f32,
    runner: f32,
}
fn empty() -> Prediction {
    Prediction {
        best: usize::MAX,
        second: usize::MAX,
        score: f32::NEG_INFINITY,
        runner: f32::NEG_INFINITY,
    }
}
fn exit(status: u32) -> ! {
    let args = [0x20026u32, status];
    unsafe {
        core::arch::asm!("svc 0x123456", in("r0") 0x20u32, in("r1") args.as_ptr(),options(noreturn))
    }
}
#[panic_handler]
fn panic(p: &core::panic::PanicInfo) -> ! {
    exit(p.location().map_or(252, |l| l.line() % 249))
}
#[inline(never)]
fn original(v: &[f32], ids: &[u32], p: &mut Prediction) {
    for (&score, &id) in v.iter().zip(ids) {
        let i = id as usize;
        if score > p.score || score == p.score && i < p.best {
            p.second = p.best;
            p.runner = p.score;
            p.score = score;
            p.best = i;
        } else if score > p.runner || score == p.runner && i < p.second {
            p.runner = score;
            p.second = i;
        }
    }
}
#[inline(never)]
fn stats(values: &[f32]) -> (f64, f64, f32) {
    let (mut sum, mut sq, mut peak) = (0f64, 0f64, f32::NEG_INFINITY);
    for &v in values {
        let x = v as f64;
        sum += x;
        sq += x * x;
        if v > peak {
            peak = v
        }
    }
    (sum, sq, peak)
}
#[no_mangle]
pub extern "C" fn generate() -> ! {
    let fpscr: u32;
    unsafe { core::arch::asm!("vmrs {},fpscr",out(reg)fpscr) };
    assert_eq!(fpscr & 0x03f70000, 0x03000000);
    const BASE: usize = 6144;
    const FIXED: usize = 6656;
    const N: usize = FIXED + 4096;
    let mut values = [0.; N];
    let mut ids = [0u32; N];
    let mut r = 42u32;
    for trial in 0..96 {
        for i in 0..N {
            r = r.wrapping_mul(1664525).wrapping_add(1013904223);
            ids[i] = (N - i) as u32;
            values[i] = match trial % 6 {
                0 => f32::from_bits([0, 0x80000000, 1, 0x80000001, 0x007fffff, 0x807fffff][i % 6]),
                1 => -((r % 7 + 1) as f32),
                2 => f32::from_bits(r & 0xff7fffff),
                3 => f32::from_bits([1, 0x800000, 0x00800001, 0x80800001][i % 4]),
                4 => {
                    if (BASE..FIXED).contains(&i) {
                        100.
                    } else {
                        (i / 2 % 5) as f32
                    }
                }
                _ => (r as i32 as f32) / 100000000.,
            };
        }
        let raw = core::hint::black_box(&values);
        let (mut old, mut new) = (empty(), empty());
        let used = FIXED + [0, 1, 11, 127, 128, 131, 1023, 4096][trial / 6 % 8];
        for (a, b) in [(0, BASE), (FIXED, used)] {
            original(&raw[a..b], &ids[a..b], &mut old);
            scores::rank(&mut new, &raw[a..b], &ids[a..b]);
            assert_eq!((old.best, old.second), (new.best, new.second));
            assert_eq!(
                (old.score.to_bits(), old.runner.to_bits()),
                (new.score.to_bits(), new.runner.to_bits())
            );
        }
        for (a, b) in [
            (0, 256),
            (256, 1536),
            (1536, 3072),
            (3072, BASE),
            (BASE, FIXED),
        ] {
            let (s, v, h) = stats(&raw[a..b]);
            let (p, q, x) = scores::moments(&raw[a..b]);
            assert_eq!(
                (s.to_bits(), v.to_bits(), h.to_bits()),
                (p.to_bits(), q.to_bits(), x.to_bits())
            );
        }
    }
    exit(250)
}

//! QEMU-only arithmetic checks. No model, GPU, USB or card access.
#![no_std]
#![no_main]
#![allow(dead_code)]

const CTX: usize = 4096;
const HEAD: usize = 64;
const REPEAT: usize = 7;
type Row = [f32; HEAD];
include!("../../ja/sarashina/src/activation.rs");
#[path = "../../ja/sarashina/src/qwen/vector.rs"]
mod vector;
fn service() {}
fn expand(x: u16) -> f32 {
    f32::from_bits(u32::from(x) << 16)
}

extern "C" {
    fn qw_copy_checked(src: *const f32, dst: *mut f32, n: usize) -> usize;
    fn qw_mul_checked(src: *const f32, dst: *mut f32, n: usize) -> usize;
}

fn exit(status: u32) -> ! {
    // ARM semihosting SYS_EXIT_EXTENDED. No host file I/O.
    let args = [0x20026u32, status];
    unsafe {
        core::arch::asm!("svc 0x123456", in("r0") 0x20u32, in("r1") args.as_ptr(), options(noreturn))
    }
}
#[panic_handler]
fn panic(_: &core::panic::PanicInfo) -> ! {
    exit(1)
}

fn check_mode() {
    let fpscr: u32;
    unsafe { core::arch::asm!("vmrs {},fpscr", out(reg) fpscr, options(nomem,nostack)) };
    assert_eq!(fpscr & 0x00370000, 0);
}

fn check_transfer() {
    for op in [qw_copy_checked, qw_mul_checked] {
        for bits in [0x7f800000, 0xff800000, 0x7fc01234, 0xffc01234] {
            for bad in 0..24 {
                let mut src = [2f32; 24];
                src[bad] = f32::from_bits(bits);
                let mut dst = [3f32; 26];
                // Copy 24 words with guards before and after the output.
                // The destination need only be four-byte aligned.
                let n = unsafe { op(src.as_ptr(), dst[1..].as_mut_ptr(), 24) };
                assert_eq!(n, 24 - bad / 8 * 8);
                assert_eq!(dst[0], 3.);
                assert!(dst[1 + bad / 8 * 8..].iter().all(|&v| v == 3.));
                check_mode();
            }
        }
    }
    let src = core::array::from_fn::<_, 24, _>(|i| i as f32 - 12.);
    let mut out = [0f32; 24];
    unsafe {
        assert_eq!(qw_copy_checked(src.as_ptr(), out.as_mut_ptr(), 24), 0);
        assert_eq!(out, src);
        assert_eq!(qw_mul_checked(src.as_ptr(), out.as_mut_ptr(), 24), 0);
    }
    assert_eq!(out, src.map(|x| x * x));
    check_mode();
}

fn check_gqa() {
    let mut seed = 1234567u32;
    let mut val = || {
        seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
        seed as i32 as f32 * 8e-10
    };
    let mut rows = || {
        core::array::from_fn::<_, CTX, _>(|_| {
            core::array::from_fn::<_, HEAD, _>(|_| (val().to_bits() >> 16) as u16)
        })
    };
    let (k, v) = (rows(), rows());
    let q: [Row; REPEAT] = core::array::from_fn(|_| core::array::from_fn(|_| val()));
    let mut scores = [[0f32; CTX]; REPEAT];
    for n in [
        1, 2, 7, 8, 9, 15, 16, 17, 46, 73, 129, 512, 1023, 2048, 4095, 4096,
    ] {
        let mut got = [[0f32; HEAD]; REPEAT];
        vector::mix(&k[..n], &v[..n], &q, &mut got, &mut scores);
        check_mode();
        for a in 0..REPEAT {
            let mut logits = [0f32; CTX];
            let mut peak = f32::NEG_INFINITY;
            for t in 0..n {
                let mut part = [0f32; 4];
                for j in 0..HEAD {
                    part[j % 4] += expand(k[t][j]) * q[a][j]
                }
                logits[t] = ((part[0] + part[1]) + (part[2] + part[3])) * 0.125;
                peak = peak.max(logits[t]);
            }
            let mut sum = 0.;
            for x in &mut logits[..n] {
                *x = exp(*x - peak);
                sum += *x
            }
            let inv = 1. / sum;
            let mut want = [0f32; HEAD];
            for t in 0..n {
                let weight = logits[t] * inv;
                assert_eq!(weight.to_bits(), scores[a][t].to_bits());
                for j in 0..HEAD {
                    want[j] += weight * expand(v[t][j])
                }
            }
            for j in 0..HEAD {
                assert_eq!(want[j].to_bits(), got[a][j].to_bits())
            }
        }
    }
}

#[no_mangle]
pub extern "C" fn generate() -> ! {
    check_transfer();
    let x = core::array::from_fn::<_, 896, _>(|i| ((i * 73 % 1021) as f32 - 512.) / 137.);
    let reference = x.iter().fold(0f64, |s, &v| s + v as f64 * v as f64);
    assert_eq!(vector::squares(&x).to_bits(), reference.to_bits());
    let mut dst = [0f32; 896];
    vector::rescale(&x, &x, &mut dst, 0.78);
    vector::combine::<false>(&mut dst, &x);
    vector::combine::<true>(&mut dst, &x);
    for (i, &v) in x.iter().enumerate() {
        assert_eq!(dst[i].to_bits(), ((v * 0.78 * v + v) * v).to_bits())
    }
    check_mode();
    for start in [-100., -80., -0.25, 0., 78.5, 100.] {
        let mut block = core::array::from_fn::<_, 8, _>(|i| start + (i as f32 - 4.) * 0.25);
        let mut scalar = block;
        activate_block(&mut scalar);
        vector::gate8(&mut block);
        assert_eq!(block.map(f32::to_bits), scalar.map(f32::to_bits));
    }
    check_gqa();
    // A normal early quit of QEMU must not look like a passed test.
    exit(42)
}

// Test-only code appended by bank.sh to an isolated copy of online.rs.
// Use the actual ARM rotator and output reader in a freestanding image.
struct Sink;
impl core::fmt::Write for Sink {
    fn write_str(&mut self, _: &str) -> core::fmt::Result {
        Ok(())
    }
}
fn status() -> u32 {
    let control: u32;
    unsafe { core::arch::asm!("vmrs {},fpscr",out(reg) control,options(nostack)) };
    control & 0x07f7_0000
}
fn check_rows() {
    turn::check(&mut Sink).unwrap();
    let mut noise = 83u32;
    let mut next = || {
        noise = noise.wrapping_mul(1664525).wrapping_add(1013904223);
        (noise as i32 % 65536) as f32 * (1. / 2048.)
    };
    let bias: [f32; QKV] = core::array::from_fn(|_| next());
    let mut pos = 0;
    while pos < CTX {
        let n = (match pos % 6 {
            0 => 1,
            1 => 2,
            _ => 3,
        })
        .min(CTX - pos);
        #[cfg(feature = "qwen-angles")]
        let rows = rotations(pos, n);
        for i in 0..n {
            let mut actual: [f32; QKV] = core::array::from_fn(|_| next());
            let mut reference = actual;
            Attn::prepare(&mut reference, &bias, pos + i, D + KV);
            let before = status();
            #[cfg(feature = "qwen-angles")]
            turn::apply(&mut actual, &bias, &rows[i]);
            #[cfg(not(feature = "qwen-angles"))]
            turn::prepare(&mut actual, &bias, pos + i);
            assert_eq!(before, status());
            assert!(actual
                .iter()
                .zip(reference)
                .all(|(x, y)| x.to_bits() == y.to_bits()));
        }
        pos += n;
    }
}
fn check_output() {
    let mut src: [f32; 2 * D] = core::array::from_fn(|i| i as f32 - 5.);
    let mut target = [-3000.; 2 * D + 2];
    for n in [32, 64, D, 2 * D] {
        target.fill(-3000.);
        turn::scatter(&src[..n], &mut target[1..=n]).unwrap();
        assert!(target[0] == -3000. && target[n + 1] == -3000.);
        for j in 0..n {
            assert_eq!(target[j + 1], src[j / 32 * 32 + j % 2 * 16 + j % 32 / 2]);
        }
        for j in 0..n {
            let old = src[j];
            src[j] = [f32::NAN, f32::INFINITY, f32::NEG_INFINITY][j % 3];
            assert_eq!(turn::scatter(&src[..n], &mut target[1..=n]), Err(14));
            assert!(target[0] == -3000. && target[n + 1] == -3000.);
            src[j] = old;
        }
    }
}
#[no_mangle]
pub extern "C" fn generate() -> ! {
    check_rows();
    check_output();
    crate::exit(253)
}

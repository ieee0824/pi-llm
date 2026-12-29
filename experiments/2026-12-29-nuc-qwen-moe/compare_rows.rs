//! The standalone binary links the same CPU library as reference.cpp.
//! Only synthetic rows with exactly representable activation scales are used.
extern crate alloc;
#[path = "../../nuc/src/qwen4/quant.rs"]
mod quant;
type Result<T> = core::result::Result<T, &'static str>;

unsafe extern "C" {
    fn baseline(
        kind: i32,
        n: i32,
        row: *const u8,
        src: *const f32,
        weights: *mut f32,
        act: *mut f32,
        dot: *mut f32,
    );
}

fn main() {
    let mut seed = 0x6f06_85a1_u32;
    let mut sample = || {
        seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
        (seed >> 24) as u8
    };
    let mut q = quant::Input::new();
    for (tag, id, block, bytes) in [
        ("Q8_0", 8, 32, 34),
        ("Q4_K", 12, 256, 144),
        ("IQ4_NL", 20, 32, 18),
    ] {
        let mut decoded = 0;
        let mut dots = 0;
        let mut exact = 0;
        let mut max_err = 0.0_f64;
        for n in [256, 512, 2048, 4096, 8192] {
            let mut x = vec![0f32; n];
            let mut row = vec![0u8; n / block * bytes];
            let mut weights = vec![0f32; n];
            let mut acts = vec![0f32; n];
            let mut rust = vec![0f32; n];
            for round in 0..16 {
                for b in row.chunks_exact_mut(bytes) {
                    b.fill_with(&mut sample);
                    b[1] = 0x24 + (b[1] & 15);
                    if id == 12 {
                        b[3] = 0x20 + (b[3] & 15);
                    } else if id == 8 {
                        // Q8 columns from the quantizer never contain -128.
                        for w in &mut b[2..] {
                            if *w == 128 {
                                *w = 129;
                            }
                        }
                    }
                }
                for (i, lane) in x.chunks_exact_mut(block).enumerate() {
                    let scale = if round == 0 {
                        0.0
                    } else {
                        1.0 / ((1 << ((round + i) % 9)) as f32)
                    };
                    for v in &mut *lane {
                        *v = (sample() as i8).max(-126).min(126) as f32 * scale;
                    }
                    lane[0] = if round % 2 == 0 {
                        -127.0 * scale
                    } else {
                        127.0 * scale
                    };
                    lane[block - 1] = -lane[0];
                }
                let mut expected = 0.0;
                // SAFETY: the three static type/length tuples above match GGML.
                // Buffers hold one complete row and independent outputs.
                unsafe {
                    baseline(
                        id,
                        n as i32,
                        row.as_ptr(),
                        x.as_ptr(),
                        weights.as_mut_ptr(),
                        acts.as_mut_ptr(),
                        &mut expected,
                    )
                };
                if id != 12 {
                    if id == 8 {
                        quant::decode_q8(&row, &mut rust);
                    } else {
                        quant::decode_iq4(&row, &mut rust);
                    }
                    for (&a, &b) in rust.iter().zip(&weights) {
                        assert_eq!(a.to_bits(), b.to_bits(), "{tag} row {round} width {n}");
                        decoded += 1;
                    }
                }
                if id == 20 {
                    continue;
                }
                assert_eq!(acts, x);
                q.prepare(&x, id == 12).unwrap();
                let actual = q.dot(&row);
                let denom = weights
                    .iter()
                    .zip(&acts)
                    .map(|(&a, &b)| (a as f64 * b as f64).abs())
                    .sum::<f64>()
                    .max(1.0);
                let error = (expected as f64 - actual as f64).abs() / denom;
                assert!(
                    error <= 2e-6,
                    "{tag} row {round} width {n} expected {expected} got {actual}"
                );
                max_err = max_err.max(error);
                dots += 1;
                exact += (expected.to_bits() == actual.to_bits()) as usize;
            }
        }
        println!("{tag} decoded_bits_equal={decoded} dots={dots} dots_bits_equal={exact} max_normalized_error={max_err:.6e}");
    }
}

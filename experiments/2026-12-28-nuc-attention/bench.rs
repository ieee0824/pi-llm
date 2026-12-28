extern crate alloc;
mod attention;
mod cases;
mod net;
mod reference;
mod wide_exp;
const CTX: usize = 4096;
fn service() {}
use cases::Apply;
use std::{hint::black_box, time::Instant};

fn main() {
    let fns: [(&str, Apply); 2] = [("original", reference::run), ("sse", attention::sse)];
    let checked = cases::verify(reference::run, attention::sse);
    eprintln!("SSE2 outputs={} normalized={} OK", checked.0, checked.1);
    if std::is_x86_feature_detected!("avx512f") {
        let verified = cases::verify(reference::run, |k, v, q, d, s| unsafe {
            attention::zmm(k, v, q, d, s, false)
        });
        assert_eq!(checked, verified);
        eprintln!("AVX-512F outputs={} normalized={} OK", checked.0, checked.1);
    } else {
        eprintln!("AVX-512F unavailable on host");
    }
    let (k, v, q) = cases::fixture(1);
    let mut dst = [[0f32; 128]; 8];
    let mut mem = vec![[0f32; CTX]; 8];
    let scores: &mut attention::Scores = mem.as_mut_slice().try_into().unwrap();
    println!("keys,pass,order,version,repeats,elapsed_ns,ns_per_key");
    for n in [128usize, 192, 256, 1024] {
        let runs = 8192usize.div_ceil(n);
        for pass in 0..8 {
            for j in 0..2 {
                let (name, f) = fns[(pass + j) % 2];
                f(&k[..n], &v[..n], &q, &mut dst, scores);
                let begin = Instant::now();
                for _ in 0..runs {
                    black_box(f)(
                        black_box(&k[..n]),
                        black_box(&v[..n]),
                        black_box(&q),
                        &mut dst,
                        scores,
                    );
                    black_box((&dst, &*scores));
                }
                let ns = begin.elapsed().as_nanos();
                println!(
                    "{n},{},{j},{name},{runs},{ns},{:.4}",
                    pass + 1,
                    ns as f64 / (n * runs) as f64
                );
            }
        }
    }
}

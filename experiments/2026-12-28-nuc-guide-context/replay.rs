//! Copied to a private build of the host tests. Never used by the EFI.
use crate::{
    accel::Matrix,
    model::{Format, Kernel, Options},
    net::VOCAB,
    trio::extend::Head,
};
use std::{env, fs, io::Read, path::PathBuf};

const D: usize = 2048;

fn fields(pred: Option<(usize, f32)>) -> String {
    let (id, score) = pred.unwrap_or((usize::MAX, 0.));
    format!("{} {:08x}", id, score.to_bits())
}

#[test]
#[ignore = "requires verified local NUC_CONTEXT_HEADS, features and Coder 3B"]
fn predict() {
    let dir = PathBuf::from(env::var_os("NUC_CONTEXT_HEADS").unwrap());
    let mut heads = Vec::new();
    for seed in [42, 43] {
        for lag in 0..=2 {
            let bytes = fs::read(dir.join(format!("lag{lag}-{seed}.bin"))).unwrap();
            heads.push((lag, Head::new(&bytes, lag).unwrap()));
        }
    }
    let mut first = Head::new(&fs::read(env::var_os("NUC_GUIDE3").unwrap()).unwrap(), 0).unwrap();
    let mut file = fs::File::open(env::var_os("NUC_CODER3").unwrap()).unwrap();
    let mut src = vec![0u8; 64 + VOCAB * D * 5 / 8];
    file.read_exact(&mut src).unwrap();
    let mut bytes = &src[64..];
    let embed = Matrix::read_as(
        &mut bytes,
        VOCAB,
        D,
        Options {
            format: Format::QW41Coder3,
            kernel: Kernel::Scalar,
        },
    );
    assert!(bytes.is_empty());
    let state = fs::read(env::var_os("NUC_DEV_FEATURES").unwrap()).unwrap();
    let mut features = state.chunks_exact(8 + 4 * D);
    assert!(features.remainder().is_empty());
    let choices = fs::read_to_string(env::var_os("NUC_CHOICES").unwrap()).unwrap();
    let (mut total, mut request, mut position) = (0, 0, 0);
    let mut past = [usize::MAX; 2];
    println!("HISTORY BEGIN");
    for line in choices.lines().filter_map(|s| s.strip_prefix("CHOICE ")) {
        let mut input = line
            .split_ascii_whitespace()
            .take(3)
            .map(|s| s.parse::<usize>().unwrap());
        let (q, j, current) = (
            input.next().unwrap(),
            input.next().unwrap(),
            input.next().unwrap(),
        );
        if q != request {
            assert_eq!(q, request + 1);
            request = q;
            position = 0;
            past.fill(usize::MAX);
        }
        assert_eq!(j, position);
        position += 1;
        let raw = features.next().unwrap();
        assert_eq!(
            u32::from_le_bytes(raw[0..4].try_into().unwrap()) as usize,
            q
        );
        assert_eq!(
            u32::from_le_bytes(raw[4..8].try_into().unwrap()) as usize,
            j
        );
        let mut last = [0f32; D];
        for (chunk, v) in raw[8..].chunks_exact(4).zip(&mut last) {
            *v = f32::from_le_bytes(chunk.try_into().unwrap());
            assert!(v.is_finite());
        }
        total += 1;
        if current >= 151643 {
            println!("STOP {q} {j}");
            past.fill(usize::MAX);
            continue;
        }
        let old = first.predict(&last, embed, current, &[]);
        print!("ROW {q} {j} {}", fields(old));
        if j >= 2 {
            assert!(past.iter().all(|&t| t < 151643));
            for (k, head) in &mut heads {
                print!(
                    " {}",
                    fields(head.predict(&last, embed, current, &past[..*k]))
                );
            }
        }
        println!();
        past = [current, past[0]];
    }
    assert_eq!((total, request), (717, 10));
    assert!(features.next().is_none());
    println!("HISTORY END {total}");
}

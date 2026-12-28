//! Private x86-64 host test. No changes to inference or EFI.
use crate::{
    accel::Matrix,
    lookahead,
    model::{Format, Kernel, Options},
    net::VOCAB,
    trio::{Guide, Policy},
};
use std::{env, fs, io::Read};

const D: usize = 2048;

fn fields(pair: Option<(usize, f32)>) -> String {
    let (id, probability) = pair.unwrap_or((usize::MAX, 0.));
    format!("{} {:08x}", id, probability.to_bits())
}

#[test]
#[ignore = "requires the 3B model and archived development features"]
fn scores() {
    let mut guide = Guide::new(Format::QW41Coder3).unwrap();
    let mut file = fs::File::open(env::var_os("NUC_CODER3").unwrap()).unwrap();
    let mut src = vec![0u8; 64 + VOCAB * D * 5 / 8];
    file.read_exact(&mut src).unwrap();
    let mut rest = &src[64..];
    let embed = Matrix::read_as(
        &mut rest,
        VOCAB,
        D,
        Options {
            format: Format::QW41Coder3,
            kernel: Kernel::Scalar,
        },
    );
    assert!(rest.is_empty());
    let raw = fs::read(env::var_os("NUC_DEV_FEATURES").unwrap()).unwrap();
    let mut features = raw.chunks_exact(8 + 4 * D);
    assert!(features.remainder().is_empty());
    let stream = fs::read_to_string(env::var_os("NUC_PREFIXES").unwrap()).unwrap();
    let (mut task, mut step, mut count) = (0, 0, 0);
    let mut prefix = Vec::new();
    println!("CUTOFF BEGIN");
    for line in stream.lines() {
        let mut row = line
            .split_ascii_whitespace()
            .map(|x| x.parse::<usize>().unwrap());
        let q = row.next().unwrap();
        if q != task {
            assert_eq!(q, task + 1);
            task = q;
            step = 0;
            prefix.clear();
            prefix.extend(row);
            assert!(!prefix.is_empty());
            continue;
        }
        assert_eq!(step, row.next().unwrap());
        let id = row.next().unwrap();
        assert_eq!(row.next(), None);
        prefix.push(id);
        let saved = features.next().unwrap();
        assert_eq!(
            q,
            u32::from_le_bytes(saved[..4].try_into().unwrap()) as usize
        );
        assert_eq!(
            step,
            u32::from_le_bytes(saved[4..8].try_into().unwrap()) as usize
        );
        let mut x = [0f32; D];
        for (v, bytes) in x.iter_mut().zip(saved[8..].chunks_exact(4)) {
            *v = f32::from_le_bytes(bytes.try_into().unwrap());
            assert!(v.is_finite());
        }
        if id >= 151643 {
            println!("STOP {q} {step}");
        } else {
            let mut copied = [usize::MAX];
            if lookahead::copy(&prefix, &mut copied) == 0 {
                copied[0] = usize::MAX;
            }
            let first = guide.candidate(&x, embed, &prefix, 0., Policy::Head);
            let blend = guide.candidate(&x, embed, &prefix, 0., Policy::Blend);
            println!(
                "AT {q} {step} {} {} {}",
                copied[0],
                fields(first),
                fields(blend)
            );
        }
        count += 1;
        step += 1;
    }
    assert!(features.next().is_none());
    assert_eq!((task, count), (10, 717));
    println!("CUTOFF END {count}");
}

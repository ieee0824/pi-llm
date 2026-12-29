//! Exercise the guest MLP with frozen development inputs. Never pass
//! successors from the archived greedy trace into any conditioned head.
use crate::{
    accel::Matrix,
    model::{Format, Kernel, Options},
    net::VOCAB,
    trio::extend::Head,
};
use std::{collections::BTreeSet, env, fs, io::Read, path::PathBuf};

const D: usize = 2048;

fn fields(pred: Option<(usize, f32)>) -> String {
    let (id, score) = pred.unwrap_or((usize::MAX, 0.));
    format!("{} {:08x}", id, score.to_bits())
}

#[test]
#[ignore = "requires teacher heads, verified NUC_DEV_FEATURES, NUC_CHOICES, NUC_CODER3"]
fn predict() {
    replay(None);
}

#[test]
#[ignore = "scores an alternate proposal head on the verified development states"]
fn alternative() {
    replay(Some(PathBuf::from(env::var_os("NUC_TEST_GUIDE").unwrap())));
}

fn replay(alternative: Option<PathBuf>) {
    let dir = PathBuf::from(env::var_os("NUC_STEP_HEADS").unwrap());
    let load = |name: &str, k| {
        let bytes = fs::read(dir.join(format!("{name}.bin"))).unwrap();
        Head::new(&bytes, k).unwrap()
    };
    let path = alternative
        .clone()
        .unwrap_or_else(|| PathBuf::from(env::var_os("NUC_GUIDE3").unwrap()));
    let mut first = Head::new(&fs::read(path).unwrap(), 0).unwrap();
    let mut ind2 = load("ind2", 0);
    let mut ind3 = load("ind3", 0);
    let mut dep2 = load("dep2", 1);
    let mut dep3 = load("dep3", 2);
    // Unrepacked embedding rows have the same QW41 C decoding as the
    // 16-row repack. Re-evaluate the archived first proposal to check it.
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
    let choices = fs::read_to_string(env::var_os("NUC_CHOICES").unwrap()).unwrap();
    let mut features = state.chunks_exact(8 + 4 * D);
    assert!(features.remainder().is_empty());
    let mut total = 0;
    println!("DRAFTS BEGIN");
    for line in choices.lines().filter_map(|s| s.strip_prefix("CHOICE ")) {
        let values = line
            .split_ascii_whitespace()
            .map(|s| s.parse::<usize>().unwrap())
            .collect::<Vec<_>>();
        let &[q, j, current, copy, head, high, blend, _] = values.as_slice() else {
            panic!()
        };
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
            continue;
        }
        let top = first.predict(&last, embed, current, &[]);
        if alternative.is_some() {
            // Compute successors only for this head's own proposal. No gold ID,
            // copy candidate, or original confidence enters the calculation.
            let second = top.and_then(|(id, _)| dep2.predict(&last, embed, current, &[id]));
            let third = top
                .zip(second)
                .and_then(|((id, _), (next, _))| dep3.predict(&last, embed, current, &[id, next]));
            println!(
                "OPTION {q} {j} {current} {} {} {}",
                fields(top),
                fields(second),
                fields(third)
            );
            continue;
        }
        let confidence = [10, 20, 30, 35, 40, 50, 60, 70, 80, 90]
            .into_iter()
            .filter(|&cut| top.is_some_and(|v| v.1 >= cut as f32 / 100.))
            .next_back()
            .unwrap_or(0);
        assert_eq!(confidence, high, "{q} {j}");
        if high != 0 {
            assert_eq!(top.unwrap().0, head);
        }
        let a = ind2.predict(&last, embed, current, &[]);
        let b = ind3.predict(&last, embed, current, &[]);
        println!("BASE {q} {j} {} {} {}", fields(top), fields(a), fields(b));
        let guesses = BTreeSet::from([copy, head, blend]);
        for id in guesses.into_iter().filter(|&t| t < 151643) {
            let u = dep2.predict(&last, embed, current, &[id]);
            let v = u.and_then(|(second, _)| dep3.predict(&last, embed, current, &[id, second]));
            println!("COND {q} {j} {id} {} {}", fields(u), fields(v));
        }
    }
    // Datasets have different numbers of questions and predictions. Require
    // the complete, verified replay, including its per-question totals.
    let mut answered = 0;
    let mut verified = 0usize;
    for line in choices.lines().filter_map(|s| s.strip_prefix("EXACT ")) {
        let (task, n) = line.split_once(' ').unwrap();
        answered += 1;
        assert_eq!(task.parse::<usize>().unwrap(), answered);
        let count = n.parse::<usize>().unwrap();
        assert!(count > 0);
        verified = verified.checked_add(count).unwrap();
    }
    assert!(answered > 0);
    assert_eq!(total, verified);
    assert_eq!(
        choices.lines().next_back().unwrap(),
        format!("REPLAY END {answered} {total}")
    );
    assert!(features.next().is_none());
    println!("DRAFTS END {total}");
}

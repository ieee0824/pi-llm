//! Private test-only hooks. Order is residual stream before blocks 2,18,33.
//! Do not read features belonging to any later position of the causal batch.
use crate::{
    accel::Matrix,
    model::{Format, Kernel, Options},
    net::VOCAB,
    trio::extend::Head,
};
use std::{
    cell::RefCell,
    env, fs,
    io::{Read, Write},
    path::PathBuf,
};

const D: usize = 2048;
const LAYERS: [usize; 3] = [2, 18, 33];

thread_local! {
    static SAVED: RefCell<Vec<Vec<f32>>> = const {RefCell::new(Vec::new())};
}

pub(crate) fn tap(layer: usize, x: &[f32]) {
    if layer == 0 {
        SAVED.with(|v| v.borrow_mut().clear());
    }
    if let Some(k) = LAYERS.iter().position(|&l| l == layer) {
        SAVED.with(|v| {
            let mut a = v.borrow_mut();
            assert_eq!(a.len(), k);
            a.push(x.to_vec());
        });
    }
}

pub(crate) fn save(out: &mut impl Write, q: usize, j: usize, row: usize) {
    out.write_all(&(q as u32).to_le_bytes()).unwrap();
    out.write_all(&(j as u32).to_le_bytes()).unwrap();
    SAVED.with(|v| {
        let a = v.borrow();
        assert_eq!(a.len(), 3);
        for layer in &*a {
            for f in &layer[row * D..][..D] {
                assert!(f.is_finite());
                out.write_all(&f.to_le_bytes()).unwrap();
            }
        }
    });
}

fn fields(pred: Option<(usize, f32)>) -> String {
    let (id, score) = pred.unwrap_or((usize::MAX, 0.));
    format!("{} {:08x}", id, score.to_bits())
}

fn read_row(buf: &mut impl Read, q: usize, j: usize, parts: usize) -> Vec<Vec<f32>> {
    let mut u32read = || {
        let mut b = [0; 4];
        buf.read_exact(&mut b).unwrap();
        u32::from_le_bytes(b)
    };
    assert_eq!((u32read() as usize, u32read() as usize), (q, j));
    let mut result = vec![vec![0.; D]; parts];
    for layer in &mut result {
        for f in layer {
            *f = f32::from_bits(u32read());
            assert!(f.is_finite());
        }
    }
    result
}

#[test]
#[ignore = "requires the verified development rows and 12 proposal heads"]
fn predict() {
    let root = PathBuf::from(env::var_os("NUC_LAYER_HEADS").unwrap());
    let mut heads = Vec::new();
    for seed in [42, 43] {
        for mode in "FEMDZC".chars() {
            let bytes = fs::read(root.join(format!("{mode}-{seed}.bin"))).unwrap();
            heads.push((
                mode,
                Head::new(&bytes, if mode == 'C' { 2 } else { 0 }).unwrap(),
            ));
        }
    }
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
    let last = fs::read(env::var_os("NUC_DEV_FEATURES").unwrap()).unwrap();
    let prev = fs::read(env::var_os("NUC_LAYER_FEATURES").unwrap()).unwrap();
    let mut last = last.as_slice();
    let mut prev = prev.as_slice();
    let choices = fs::read_to_string(env::var_os("NUC_CHOICES").unwrap()).unwrap();
    let mut total = 0;
    println!("LAYERS BEGIN");
    for line in choices.lines().filter_map(|s| s.strip_prefix("CHOICE ")) {
        let mut data = line
            .split_ascii_whitespace()
            .take(3)
            .map(|s| s.parse::<usize>().unwrap());
        let (q, j, current) = (
            data.next().unwrap(),
            data.next().unwrap(),
            data.next().unwrap(),
        );
        let f = read_row(&mut last, q, j, 1);
        let layers = read_row(&mut prev, q, j, 3);
        total += 1;
        if current >= 151643 {
            println!("STOP {q} {j}");
            continue;
        }
        let mixed: Vec<_> = (0..D).map(|i| layers[i % 3][i]).collect();
        print!("ROW {q} {j}");
        for (mode, head) in &mut heads {
            let v = if *mode == 'C' {
                head.predict_layers(embed, current, &layers)
            } else {
                let part = match mode {
                    'F' => &f[0],
                    'E' => &layers[0],
                    'M' => &layers[1],
                    'D' => &layers[2],
                    'Z' => &mixed,
                    _ => panic!(),
                };
                head.predict(part, embed, current, &[])
            };
            print!(" {}", fields(v));
        }
        println!();
    }
    assert!(prev.is_empty() && last.is_empty() && total == 717);
    println!("LAYERS END {total}");
}

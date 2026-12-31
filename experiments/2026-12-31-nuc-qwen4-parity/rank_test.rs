#[path = "../../nuc/src/qwen4/rank.rs"]
mod rank;
use std::io::{Read, Write};
fn main() {
    let mut oracle = std::process::Command::new(std::env::args().nth(1).unwrap())
        .stdin(std::process::Stdio::piped())
        .stdout(std::process::Stdio::piped())
        .spawn()
        .unwrap();
    let mut state = 123456789u32;
    let mut input = oracle.stdin.take().unwrap();
    let mut output = oracle.stdout.take().unwrap();
    let mut expected = Vec::new();
    let mut request = Vec::new();
    for i in 0..25000 {
        let n = if i < 24000 { 256 } else { 513 + i % 512 };
        let p: Vec<_> = (0..n)
            .map(|j| {
                state ^= state << 13;
                state ^= state >> 17;
                state ^= state << 5;
                (match i % 12 {
                    0 => 0,
                    1 => j / 3,
                    2 => (n - j) / 2,
                    3 => j % 3,
                    4 => state as usize % 2,
                    5 => state as usize % 32,
                    6 => state as usize % 256,
                    7 if j < 4 => 0,
                    7 => j,
                    8 => j.min(n - j),
                    9 => {
                        if j == 63 || j == 255 {
                            1
                        } else {
                            0
                        }
                    }
                    _ => state as usize % 4096,
                }) as u32
            })
            .map(|x| x as f32)
            .collect();
        request.extend_from_slice(&(n as u32).to_ne_bytes());
        for x in &p {
            request.extend_from_slice(&x.to_ne_bytes());
        }
        let ids = if n == 256 {
            rank::experts(p.as_slice().try_into().unwrap()).to_vec()
        } else {
            let mut rows: Vec<_> = p.iter().enumerate().map(|(j, &x)| (x, j)).collect();
            rank::blocks(&mut rows, 512);
            let mut ids: Vec<_> = rows[..512].iter().map(|r| r.1).collect();
            ids.sort_unstable();
            ids
        };
        expected.push(ids);
    }
    let writer = std::thread::spawn(move || input.write_all(&request).unwrap());
    let mut bad = 0;
    for (i, ids) in expected.into_iter().enumerate() {
        let mut data = vec![0; 4 * ids.len()];
        output.read_exact(&mut data).unwrap();
        let got: Vec<_> = data
            .chunks_exact(4)
            .map(|b| u32::from_ne_bytes(b.try_into().unwrap()) as usize)
            .collect();
        if i == 0 || i == 9 {
            println!("{i} {got:?}");
        }
        if got != ids {
            bad += 1;
            if bad <= 5 {
                eprintln!(
                    "{i} {:?} {:?}",
                    got.iter().filter(|x| !ids.contains(x)).collect::<Vec<_>>(),
                    ids.iter().filter(|x| !got.contains(x)).collect::<Vec<_>>()
                );
            }
        }
    }
    writer.join().unwrap();
    assert!(oracle.wait().unwrap().success());
    assert_eq!(bad, 0);
}

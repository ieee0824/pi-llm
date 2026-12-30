//! Count exact layout eligibility. Feed whole GGUF tiles from scan.py.
use std::io::{self, Read};

fn main() {
    let mut f = io::stdin().lock();
    let mut histogram = [0usize; 256];
    let (mut n, mut zero, mut seven, mut range) = (0u64, 0u64, 0u64, 0u64);
    let mut data = Vec::new();
    let mut id = 0;
    loop {
        let mut h = [0; 8];
        if f.read(&mut h[..1]).unwrap() == 0 {
            break;
        }
        f.read_exact(&mut h[1..]).unwrap();
        let cols = u32::from_le_bytes(h[..4].try_into().unwrap()) as usize;
        let rows = u32::from_le_bytes(h[4..].try_into().unwrap()) as usize;
        if rows == 0 {
            assert!((1..=20_000_000).contains(&cols));
            let mut buf = vec![0; 34 * 32768];
            let mut left = cols;
            while left != 0 {
                let count = left.min(buf.len() / 34);
                let span = &mut buf[..count * 34];
                f.read_exact(span).unwrap();
                for block in span.chunks_exact(34) {
                    let mut lo = i8::MAX;
                    let mut hi = i8::MIN;
                    for &v in &block[2..] {
                        histogram[v as usize] += 1;
                        lo = lo.min(v as i8);
                        hi = hi.max(v as i8);
                    }
                    zero += u64::from(lo == 0 && hi == 0);
                    seven += u64::from(lo >= -64 && hi <= 63);
                    range += u64::from((hi as i16 - lo as i16) < 128);
                }
                left -= count;
            }
            n += cols as u64;
            continue;
        }
        assert!(rows <= 8192);
        assert_eq!(rows % 8, 0);
        assert!(matches!(cols, 256 | 512 | 2048 | 4096 | 8192));
        let mut min = 255;
        let mut max = 0;
        let (mut pos, mut neg, mut half, mut normal, mut small) = (0, 0, 0, 0, 0);
        data.resize(cols * 8 * 2, 0);
        for _ in 0..rows / 8 {
            f.read_exact(&mut data).unwrap();
            let (mut a, mut b, mut z) = (255, 0, 0);
            for w in data.chunks_exact(2) {
                let v = u16::from_le_bytes([w[0], w[1]]);
                if v & 0x7fff == 0 {
                    if v == 0 {
                        pos += 1;
                    } else {
                        neg += 1;
                    }
                    z += 1;
                } else {
                    let e = ((v >> 7) & 255) as i32;
                    assert!(e > 0 && e < 255);
                    a = a.min(e);
                    b = b.max(e);
                }
            }
            min = min.min(a);
            max = max.max(b);
            if b - a <= 29 {
                half += 1;
            }
            if z == 0 {
                normal += 1;
            }
            if z == 0 && b < 128 {
                small += 1;
            }
        }
        println!(
            "{} {} {} {} {} {} {} {} {}",
            id,
            min - 127,
            max - 127,
            pos,
            neg,
            half,
            normal,
            small,
            rows / 8
        );
        id += 1;
    }
    println!("q8 {n} {zero} {seven} {range}");
    println!("{histogram:?}");
}

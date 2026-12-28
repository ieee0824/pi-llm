//! Strict independent reader for the emitted subset, never sent to firmware.
use super::{encode, Output};

fn emulate(words: &[u32], page: u32) -> Option<i64> {
    if words.len() % 16 != 0 || words.len() > 992 {
        return None;
    }
    let mut regs = [0xf00df00d_4a4a4a4au64; 16];
    let mut result = [0u32; 3];
    let mut stores = 0;
    let mut cur = 0;
    while cur < words.len() {
        let h = words[cur];
        cur += 1;
        if h == 0 {
            continue;
        }
        if stores == 3 || h >> 29 != 0 {
            return None;
        }
        let n = (h & 0xff) as usize + 1;
        let args = words.get(cur..cur + n)?;
        cur += n;
        match h >> 23 {
            34 if h & 0x7fff00 == 0 && n % 4 == 0 && stores == 0 => {
                for pair in args.chunks_exact(2) {
                    if !(0x2600..=0x2644).contains(&pair[0]) || pair[0] & 3 != 0 {
                        return None;
                    }
                    let slot = usize::try_from((pair[0] - 0x2600) / 8).ok()?;
                    let shift = if pair[0] & 4 == 0 { 0 } else { 32 };
                    regs[slot] =
                        (regs[slot] & !(0xffff_ffffu64 << shift)) | (u64::from(pair[1]) << shift);
                }
            }
            26 if h & 0x7fff00 == 0 && n % 4 == 0 && stores == 0 => {
                let (mut a, mut b, mut acc) = (0u64, 0u64, 0u64);
                for (i, &cmd) in args.iter().enumerate() {
                    let to = ((cmd >> 10) & 1023) as usize;
                    let from = (cmd & 1023) as usize;
                    match (i % 4, cmd >> 20, to, from) {
                        (0, 128, 32, 0..=8) => a = regs[from],
                        (1, 128, 33, 0..=8) => b = regs[from],
                        (2, 256, 0, 0) => acc = a.wrapping_add(b),
                        (2, 257, 0, 0) => acc = a.wrapping_sub(b),
                        (3, 384, 0..=8, 49) => regs[to] = acc,
                        _ => return None,
                    }
                }
            }
            36 if h == 0x1240_0002 && stores < 2 => {
                if args
                    != [
                        0x2600 + 4 * stores as u32,
                        page + 128 + 4 * stores as u32,
                        0,
                    ]
                {
                    return None;
                }
                result[stores] = (regs[0] >> (32 * stores)) as u32;
                stores += 1;
            }
            32 if h == 0x1040_0002 && stores == 2 => {
                if args != [page + 136, 0, 0x51573431] {
                    return None;
                }
                result[2] = args[2];
                stores += 1;
            }
            _ => return None,
        }
    }
    if stores != 3 {
        return None;
    }
    Some((i64::from(result[1]) << 32) | i64::from(result[0]))
}

fn check(codes: [u8; 32], xs: [i16; 32]) -> usize {
    let expected: i64 = codes
        .iter()
        .zip(xs)
        .map(|(&w, x)| (i64::from(w) - 8) * i64::from(x))
        .sum();
    let place = 0xfe10_0000;
    let words = encode(&codes, &xs, Output::new(place).unwrap()).unwrap();
    assert_eq!(emulate(&words, place), Some(expected));
    words.len() * 4
}

#[test]
fn each_coefficient_in_every_lane() {
    let indices = core::array::from_fn(|i| {
        if i % 2 == 0 {
            32767 - i as i16
        } else {
            -32768 + i as i16
        }
    });
    for lane in 0..32 {
        for code in 0..16 {
            let mut c = [8; 32];
            c[lane] = code;
            check(c, indices);
        }
    }
}

#[test]
fn mixed_and_extreme_signed_inputs() {
    let mut sizes = Vec::new();
    for seed in 0u32..256 {
        let mut r = seed;
        let mut rnd = || {
            r = r.wrapping_mul(1664525).wrapping_add(1013904223);
            r
        };
        let c = core::array::from_fn(|_| (rnd() >> 28) as u8);
        let x = core::array::from_fn(|_| (rnd() >> 16) as i16);
        sizes.push(check(c, x));
    }
    for q in [0, 1, 8, 15] {
        for x in [i16::MIN, 0, i16::MAX] {
            sizes.push(check([q; 32], [x; 32]));
        }
    }
    println!(
        "cases={} min={} max={}",
        sizes.len(),
        sizes.iter().min().unwrap(),
        sizes.iter().max().unwrap()
    );
}

#[test]
fn malformed_or_redirected_commands_are_rejected() {
    for p in [0, 4095, 0x1ff0, 0xfffff000] {
        assert!(Output::new(p).is_none());
    }
    let place = 0x5000;
    let o = Output::new(place).unwrap();
    assert!(encode(&[16; 32], &[1; 32], o).is_none());
    let w = encode(&[1; 32], &[1; 32], o).unwrap();
    assert!(emulate(&w, place + 4096).is_none());
    assert!(emulate(&w[..w.len() - 16], place).is_none());
    for (pos, value) in [
        (0, 0xdeadbeef),
        (1, 0x110000ff),
        (2, 0x2080),
        (3 + 35, 0xffff_ffff),
    ] {
        let mut bad = w.clone();
        bad[pos] = value;
        assert!(emulate(&bad, place).is_none());
    }
}

#[derive(Default)]
struct Stats {
    examined: u64,
    initial_diff: u64,
    first_sum_diff: u64,
    last_diff: u64,
    reachable: u64,
    first_example: Option<(u32, u32, u32)>,
    first_witness: Option<(u32, u32, u32, u32)>,
}

fn witness(target: f32) -> Option<(u32, u32, u32, u32)> {
    for n in -115..=0 {
        let guess = (f64::from(target) + (n as f64) * std::f64::consts::LN_2) as f32;
        for offset in -8..=8 {
            let x = f32::from_bits(guess.to_bits().wrapping_add_signed(offset));
            if !(-80.0..=0.0).contains(&x) {
                continue;
            }
            let (scale, r) = exp_parts(x);
            if r.to_bits() != target.to_bits() {
                continue;
            }
            let a = exp(x).to_bits();
            let b = (scale * approximate(r)).to_bits();
            if a != b {
                return Some((x.to_bits(), r.to_bits(), a, b));
            }
        }
    }
    None
}

fn test(start: u32, last: u32, negative: bool) {
    let mut s = Stats::default();
    for id in start..=last {
        let r = f32::from_bits(id | ((negative as u32) << 31));
        s.examined += 1;
        let x = r / 5040.0;
        let y = r * (1.0f32 / 5040.0);
        if x.to_bits() == y.to_bits() {
            continue;
        }
        s.initial_diff += 1;
        if (1.0 / 720.0 + x).to_bits() == (1.0 / 720.0 + y).to_bits() {
            continue;
        }
        s.first_sum_diff += 1;
        let a = original(r).to_bits();
        let b = approximate(r).to_bits();
        if a == b {
            continue;
        }
        s.last_diff += 1;
        s.first_example.get_or_insert((r.to_bits(), a, b));
        if let Some(example) = witness(r) {
            s.reachable += 1;
            s.first_witness.get_or_insert(example);
        }
    }
    println!("negative={negative} start={start:08x} end={last:08x} n={} term_diff={} first_sum_diff={} poly_diff={} witnesses={} first_poly(r,ref,mul)={:08x?} first_exp(x,r,ref,mul)={:08x?}",
        s.examined,s.initial_diff,s.first_sum_diff,s.last_diff,s.reachable,s.first_example,s.first_witness);
}

fn main() {
    let tiny = f32::from_bits((127 - 22) << 23);
    let c = 1.0f32 / 720.0;
    for r in [-tiny, tiny] {
        assert_eq!(c.to_bits(), (c + r / 5040.0).to_bits());
        assert_eq!(c.to_bits(), (c + r * (1.0f32 / 5040.0)).to_bits());
    }
    println!(
        "tiny endpoints ±2^-22 after first sum agree with {:08x}",
        c.to_bits()
    );
    let mid = 0.35f32.to_bits();
    for neg in [true, false] {
        test(tiny.to_bits(), mid, neg);
        test(mid + 1, 0.5f32.to_bits(), neg);
    }
}

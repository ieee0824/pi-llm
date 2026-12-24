fn signed(bits: u32, neg: bool) -> f32 {
    f32::from_bits(bits | ((neg as u32) << 31))
}
fn bucket(bits: u32, neg: bool) -> u32 {
    let scale = exp_parts(signed(bits, neg)).0.to_bits();
    assert_eq!(scale & ((1 << 23) - 1), 0);
    (scale >> 23).abs_diff(127)
}
fn first(n: u32, neg: bool) -> u32 {
    let mut left = 0;
    let mut right = 80f32.to_bits() + 1;
    while left < right {
        let mid = left + (right - left) / 2;
        if bucket(mid, neg) < n {
            left = mid + 1;
        } else {
            right = mid;
        }
    }
    left
}
fn bounds(neg: bool) {
    let mut next = 0;
    let mut max = 0.0f32;
    let mut at = 0;
    let mut maxn = 0;
    let last_n = bucket(80f32.to_bits(), neg);
    assert_eq!(last_n, 115);
    for n in 0..=last_n {
        let lo = first(n, neg);
        let hi = first(n + 1, neg) - 1;
        assert!(lo == next && lo <= hi);
        next = hi + 1;
        for b in [lo, hi] {
            assert_eq!(bucket(b, neg), n);
            let x = signed(b, neg);
            let (scale, r) = exp_parts(x);
            if r.abs() > max {
                max = r.abs();
                at = x.to_bits();
                maxn = n;
            }
            assert!(r.abs() <= 0.35f32);
            assert_eq!(exp(x).to_bits(), (scale * horner(r, true)).to_bits());
        }
    }
    assert_eq!(next, 80f32.to_bits() + 1);
    println!("negative={neg} intervals={} covered={next} peak_abs_r={max:?} bits={:08x} at_x={at:08x} abs_n={maxn}",last_n+1,max.to_bits());
}

// Independent loop, both Horner recurrences always run to the last add.
fn horner(r: f32, mul: bool) -> f32 {
    let mut p = if mul {
        r * (1.0f32 / 5040.0)
    } else {
        r / 5040.0
    };
    for c in [1.0f32 / 720.0, 1.0 / 120.0, 1.0 / 24.0, 1.0 / 6.0, 0.5, 1.0] {
        p = (c + p) * r;
    }
    1.0 + p
}
fn main() {
    let w = f32::from_bits(0xbeddd7dc);
    assert_eq!(horner(w, false).to_bits(), 0x3f25fbd8);
    assert_eq!(horner(w, true).to_bits(), 0x3f25fbd7);
    for sign in [false, true] {
        bounds(sign);
        let mut count = 0u32;
        let mut diff = 0u32;
        for b in ((127 - 22) << 23)..=0.35f32.to_bits() {
            let r = signed(b, sign);
            let a = horner(r, false);
            let m = horner(r, true);
            diff += u32::from(a.to_bits() != m.to_bits());
            count += 1;
        }
        println!("independent negative={sign} n={count} differences={diff}");
        assert_eq!(diff, 0);
    }
    println!("PASS bounds and independent Horner");
}

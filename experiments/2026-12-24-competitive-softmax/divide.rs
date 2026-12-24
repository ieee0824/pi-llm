// Finite binary32 numerator, 1 <= denominator <= 5040, round to nearest even.
// Returned boolean indicates a fall back to ordinary division.
const LEAD: u32 = 1 << 23;
struct Divisor {
    d: f32,
    inv32: f32,
    inv64: f64,
    tiny: f32,
    exp: u32,
    mant: u32,
    factor: u32,
}
impl Divisor {
    fn new(d: f32) -> Self {
        assert!((1.0..=5040.0).contains(&d));
        let mant = LEAD | (d.to_bits() & (LEAD - 1));
        Self {
            d,
            inv32: 1.0 / d,
            inv64: 1.0 / f64::from(d),
            tiny: d * f32::MIN_POSITIVE,
            exp: d.to_bits() >> 23,
            mant,
            factor: (((1_u64 << 55) - 1) / u64::from(mant)) as u32,
        }
    }
    fn wide(&self, a: f32) -> (f32, bool) {
        if a == 0.0 {
            return (a, false);
        }
        if a.abs() < self.tiny {
            return (a / self.d, true);
        }
        ((f64::from(a) * self.inv64) as f32, false)
    }
    fn high(&self, a: f32) -> (f32, bool) {
        let bits = a.to_bits();
        let abs = bits & 0x7fff_ffff;
        if abs == 0 {
            return (a, false);
        }
        let m = LEAD | (abs & (LEAD - 1));
        let shift = u32::from(m < self.mant);
        let e = ((abs >> 23) + 127) as i32 - (self.exp + shift) as i32;
        if e <= 0 {
            return (a / self.d, true);
        }
        let u = m << shift;
        let p = u64::from(u) * u64::from(self.factor);
        let lo = p as u32;
        // The true significand in fixed-point units is in (p, p+u].
        const MID: u32 = 1 << 31;
        if (MID - u..MID).contains(&lo) {
            return (a / self.d, true);
        }
        let rounded = (p >> 32) as u32 + (lo >> 31);
        let value = (((e as u32 - 1) << 23) + rounded) | (bits & 0x8000_0000);
        (f32::from_bits(value), false)
    }
}

#[derive(Default, Clone, Copy)]
struct Counts {
    n: usize,
    zeros: usize,
    fp32_diff: usize,
    w_diff: usize,
    w_slow: usize,
    i_diff: usize,
    i_slow: usize,
    example: Option<(u32, u32, u32, u32)>,
}
impl Counts {
    fn add(&mut self, a: f32, d: &Divisor) {
        let correct = (a / d.d).to_bits();
        let usual = (a * d.inv32).to_bits();
        let (w, ws) = d.wide(a);
        let (i, is) = d.high(a);
        self.n += 1;
        self.zeros += usize::from(a == 0.0);
        if usual != correct {
            self.fp32_diff += 1;
            self.example
                .get_or_insert((a.to_bits(), d.d.to_bits(), correct, usual));
        }
        self.w_diff += usize::from(w.to_bits() != correct);
        self.i_diff += usize::from(i.to_bits() != correct);
        self.w_slow += usize::from(ws);
        self.i_slow += usize::from(is);
    }
    fn report(&self, label: &str) {
        println!("{label} n={} zero={} fp32_diff={} wide_diff={} wide_slow={} high_diff={} high_slow={} ex(a,d,ref,single)={:08x?}",
            self.n,self.zeros,self.fp32_diff,self.w_diff,self.w_slow,self.i_diff,self.i_slow,self.example);
        assert_eq!((self.w_diff, self.i_diff), (0, 0));
    }
}

fn boundary() {
    for d in [1.0, 3.0, f32::from_bits(0x3fff_ffff), 5040.0] {
        let div = Divisor::new(std::hint::black_box(d));
        let mut all = Counts::default();
        let mut small = Counts::default();
        for frac in 0..LEAD {
            let bits = (125 << 23) | frac | ((frac & 1) << 31);
            all.add(f32::from_bits(bits), &div);
        }
        for exp in 0..=254 {
            for f in [0, 1, LEAD / 2, LEAD - 2, LEAD - 1] {
                for sign in [0, 1] {
                    small.add(f32::from_bits((sign << 31) | (exp << 23) | f), &div)
                }
            }
        }
        all.report(&format!("full d={d}"));
        small.report(&format!("edge d={d}"));
    }
}

struct Rng(u64);
impl Rng {
    fn next(&mut self) -> u32 {
        self.0 = self
            .0
            .wrapping_mul(6364136223846793005)
            .wrapping_add(1442695040888963407);
        (self.0 >> 32) as u32
    }
}

fn rows() {
    let mut rng = Rng(2026122408);
    let fixed = Divisor::new(5040.0);
    let mut inner = Counts::default();
    let mut outer = Counts::default();
    let mut raw_diff = 0;
    let mut exp_diff = [0; 3];
    let mut combined = [0; 3];
    let mut mismatched_rows = [0; 3];
    let mut count = 0;
    for len in [1, 2, 16, 129, 513, 1025, 2047, 2048] {
        let (mut rlo, mut rhi) = ([usize::MAX; 3], [0; 3]);
        let mut group_diff = [0; 3];
        let pre = outer;
        for row in 0..128 {
            count += 1;
            let mut score = Vec::<f32>::with_capacity(len);
            for i in 0..len {
                let u = (rng.next() >> 8) as f32 * (1.0 / 16777216.0);
                score.push(match row % 4 {
                    0 => 0.0,
                    1 => 16.0 * u - 8.0,
                    2 => {
                        if i == 0 {
                            0.0
                        } else {
                            -79.0 - 2.0 * u
                        }
                    }
                    _ => {
                        if i % 16 == 15 {
                            -80.0
                        } else {
                            0.0
                        }
                    }
                });
            }
            let mut reference = score.clone();
            normalize(&mut reference);
            let peak = score.iter().copied().fold(f32::NEG_INFINITY, f32::max);
            let mut z = Vec::with_capacity(len);
            let mut denom = 0.0f64;
            let mut corrected = [0.0f64; 3];
            for s in score {
                let v = s - peak;
                let plain = exp(v);
                let alt = [
                    exp_by(v, |r| {
                        inner.add(r, &fixed);
                        r * fixed.inv32
                    }),
                    exp_by(v, |r| fixed.wide(r).0),
                    exp_by(v, |r| fixed.high(r).0),
                ];
                for k in 0..3 {
                    exp_diff[k] += usize::from(plain.to_bits() != alt[k].to_bits());
                    corrected[k] += f64::from(alt[k]);
                }
                denom += f64::from(plain);
                z.push((plain, alt));
            }
            let div = Divisor::new(denom as f32);
            let alt = corrected.map(|d| Divisor::new(d as f32));
            let p = outer;
            let mut differs = [false; 3];
            for ((a, vs), r) in z.into_iter().zip(&reference) {
                assert_eq!((a / div.d).to_bits(), r.to_bits());
                outer.add(a, &div);
                raw_diff +=
                    usize::from(((f64::from(a) * (1.0 / denom)) as f32).to_bits() != r.to_bits());
                let out = [
                    vs[0] * alt[0].inv32,
                    alt[1].wide(vs[1]).0,
                    alt[2].high(vs[2]).0,
                ];
                for k in 0..3 {
                    let different = out[k].to_bits() != r.to_bits();
                    combined[k] += usize::from(different);
                    group_diff[k] += usize::from(different);
                    differs[k] |= different;
                }
            }
            let sample = [
                outer.fp32_diff - p.fp32_diff,
                outer.w_slow - p.w_slow,
                outer.i_slow - p.i_slow,
            ];
            for k in 0..3 {
                mismatched_rows[k] += usize::from(differs[k]);
                rlo[k] = rlo[k].min(sample[k]);
                rhi[k] = rhi[k].max(sample[k]);
            }
        }
        println!("len={len} n={} single_diff={} wide_slow={} high_slow={} min={rlo:?} max={rhi:?} combined_diff={group_diff:?}",
            outer.n-pre.n,outer.fp32_diff-pre.fp32_diff,outer.w_slow-pre.w_slow,outer.i_slow-pre.i_slow);
    }
    inner.report("term/5040");
    outer.report("normalization");
    println!("rows={count} skip_denom_cast_diff={raw_diff} exp_diff={exp_diff:?} combined_diff={combined:?} changed_rows={mismatched_rows:?}");
    assert_eq!(&exp_diff[1..], &[0, 0]);
    assert_eq!(&combined[1..], &[0, 0]);
    assert!(outer.w_slow * 20 < outer.n && outer.i_slow * 20 < outer.n);
}
fn main() {
    boundary();
    rows();
    println!("PASS wide and high");
}

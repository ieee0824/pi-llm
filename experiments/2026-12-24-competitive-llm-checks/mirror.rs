// Positive half of the rotated/biased product table. The zero row entry
// must be 0, otherwise exponent correction would turn it into a nonzero.
const fn positive<const S: usize>() -> [[u32; S]; 128] {
    let mut out = [[0; S]; 128];
    let mut i = 0;
    while i < 128 {
        let scale = f32::from_bits(0x3f800000 | (i as u32) << 16) / (S - 1) as f32;
        let mut m = 1;
        while m < S {
            out[i][m] = ((scale * m as f32).to_bits() + (8 << 23)).rotate_left(1);
            m += 1;
        }
        i += 1;
    }
    out
}
static HALF_K: [[u32; 128]; 128] = positive();
static HALF_V: [[u32; 64]; 128] = positive();

fn convert(q: usize, s: usize) -> usize {
    let magnitude = q.abs_diff(s - 1);
    magnitude | (usize::from(q < s - 1) * s)
}

fn restore<const S: usize>(table: &[[u32; S]; 128], peak: u16, code: usize) -> f32 {
    let e = u32::from(peak >> 7);
    let mag = code & (S - 1);
    let sign = code >> S.ilog2();
    assert!(sign < 2 && (mag > 0 || sign == 0));
    if !((S.ilog2() + 1)..=253).contains(&e) {
        let scale = if peak == 0 {
            1.0
        } else {
            from_bf(peak) / (S - 1) as f32
        };
        let x = mag as f32;
        return (if sign == 1 { -x } else { x }) * scale;
    }
    let val = table[(peak & 127) as usize][mag] | sign as u32;
    let bias = (e << 23).wrapping_sub(135 << 23);
    f32::from_bits(
        val.rotate_right(1)
            .wrapping_add(bias & (((val as i32) >> 31) as u32)),
    )
}

// Bytewise conversion is only for a host reference. A native implementation
// would emit sign and magnitude at the point of quantization.
fn field(buf: &[u8], i: usize, b: usize) -> usize {
    (0..b)
        .map(|k| {
            let pos = i * b + k;
            usize::from((buf[pos / 8] >> (pos % 8)) & 1) << k
        })
        .sum()
}

fn row<const S: usize>(xs: &[f32; HEAD], table: &[[u32; S]; 128]) -> (u32, u32) {
    let b = (S.ilog2() + 1) as usize;
    let mut old = [0; 84];
    let old = &mut old[..width(b)];
    put(old, xs, b);
    let mut reference = [0.0; HEAD];
    get(old, b, &mut reference);
    let peak = xs.iter().map(|&x| to_bf(x) & 0x7fff).max().unwrap();
    let mut new = [0u8; 80];
    let (mut orig, mut half) = (0_u32, 0_u32);
    for i in 0..HEAD {
        let q = field(&old[4..], i, b);
        let c = convert(q, S);
        orig |= 1 << (q / 8);
        half |= 1 << ((c & (S - 1)) / 8);
        for k in 0..b {
            let pos = i * b + k;
            new[pos / 8] |= (((c >> k) & 1) as u8) << (pos % 8);
        }
    }
    for (i, &x) in reference.iter().enumerate() {
        let c = field(&new, i, b);
        assert_eq!(
            x.to_bits(),
            restore(table, peak, c).to_bits(),
            "peak={peak} i={i} b={b}"
        );
    }
    (orig.count_ones(), half.count_ones())
}

fn inspect<const S: usize, const C: usize>(
    half: &[[u32; S]; 128],
    old: &[[u32; C]; 128],
    rng: &mut Rng,
) {
    assert_eq!(C, 2 * S);
    for i in 0..128 {
        assert_eq!(&old[i][S - 1..C - 1], &half[i]);
    }
    assert_eq!(size_of_val(old), 2 * size_of_val(half));
    let mut products = 0;
    for peak in 0u16..=0x7f7f {
        let scale = if peak == 0 {
            1.0
        } else {
            from_bf(peak) / (S - 1) as f32
        };
        for q in 0..C - 1 {
            let c = convert(q, S);
            assert_ne!(c, S);
            let reference = (q as i32 - (S - 1) as i32) as f32 * scale;
            assert_eq!(reference.to_bits(), restore(half, peak, c).to_bits());
            products += 1;
        }
        let mut xs = std::array::from_fn(|i| {
            let v = from_bf(((i + 1) * peak as usize / HEAD) as u16);
            if i % 2 == 0 {
                v
            } else {
                -v
            }
        });
        xs[0] = from_bf(peak);
        row(&xs, half);
    }
    let (mut a, mut b) = (0, 0);
    let mut ranges = (u32::MAX, 0, u32::MAX, 0);
    for _ in 0..1024 {
        let xs = std::array::from_fn(|_| rng.next() as i32 as f32 / 16777216.0);
        let (x, y) = row(&xs, half);
        a += x;
        b += y;
        ranges = (
            ranges.0.min(x),
            ranges.1.max(x),
            ranges.2.min(y),
            ranges.3.max(y),
        );
    }
    println!("bits={} bytes={} -> {} products={} rows={} values={} groups_per_synthetic_row={:.4} -> {:.4} ranges={}..{} -> {}..{}",
        S.ilog2()+1,size_of_val(old),size_of_val(half),products,32640+1024,(32640+1024)*HEAD,
        a as f64/1024.,b as f64/1024.,ranges.0,ranges.1,ranges.2,ranges.3);
}
fn main() {
    let mut rng = Rng(2026122406);
    inspect(&HALF_K, &K_PRODUCTS, &mut rng);
    inspect(&HALF_V, &V_PRODUCTS, &mut rng);
    println!("PASS mirror");
}

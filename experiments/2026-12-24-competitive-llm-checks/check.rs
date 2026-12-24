//! Host-only exactness and abstract operation counts. See the companion log.
#![allow(dead_code)]

use std::collections::BTreeSet;
include!("index.rs");
mod prefix;
mod sfm;
mod tokenizer;
use sfm::{from_bf, to_bf};
include!("kv.rs");
include!("top.rs");

#[derive(Default, Clone, Copy)]
struct Counts {
    bytes: usize,
    queries: usize,
    slots: usize,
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

type Word = Vec<usize>;

fn upper(words: &[Word], prior: &[usize]) -> usize {
    let mut prefixes = BTreeSet::new();
    for w in words {
        for k in 2..w.len() {
            prefixes.insert(&w[..k]);
        }
    }
    let mut answer = 0;
    for q in prefixes {
        let d = words
            .iter()
            .filter(|w| w.len() > q.len() && w.starts_with(q))
            .count();
        let t = words.iter().any(|w| w == q);
        let missed = usize::from(!t && !prior.starts_with(q));
        answer += (if q.len() == 2 { 2 } else { 1 }) * (d - missed);
    }
    answer
}

// Give the edge in the previous request priority over END. For other
// branches, sort END first, then actual tokens. Token values have no sentinel.
fn order(words: &[Word], prior: &[usize]) -> Vec<usize> {
    let mut ids = (0..words.len()).collect::<Vec<_>>();
    ids.sort_by(|&i, &j| {
        let (a, b) = (&words[i], &words[j]);
        let k = a.iter().zip(b).take_while(|(x, y)| x == y).count();
        if k < prior.len() && a[..k] == prior[..k] {
            let a_first = a.get(k) == prior.get(k);
            let b_first = b.get(k) == prior.get(k);
            if a_first != b_first {
                return b_first.cmp(&a_first);
            }
        }
        a.get(k).cmp(&b.get(k))
    });
    ids
}

fn exhaustive(ids: &mut [usize], reuse: &[Vec<usize>], prev: usize) -> (usize, usize) {
    if ids.is_empty() {
        return (0, 1);
    }
    let mut best = 0;
    let mut count = 0;
    for i in 0..ids.len() {
        ids.swap(0, i);
        let next = ids[0];
        let (tail, n) = exhaustive(&mut ids[1..], reuse, next);
        best = best.max(tail + reuse[prev][ids[0]]);
        count += n;
        ids.swap(0, i);
    }
    (best, count)
}

#[derive(Default)]
struct Schedules {
    tests: usize,
    perms: usize,
    lex_loss: usize,
    max_loss: usize,
    total_best: usize,
    total_lex: usize,
    total_input: usize,
}
impl Schedules {
    fn check(&mut self, words: &[Word], prior: &[usize]) {
        let n = words.len();
        let mut p = prefix::Prefix::blank();
        let reuse: Vec<Vec<_>> = words
            .iter()
            .map(|x| x.as_slice())
            .chain([prior])
            .map(|a| {
                p.begin();
                p.commit(1, b'Y', a);
                let old = p.begin();
                words.iter().map(|b| p.common(old, 1, b'Y', b)).collect()
            })
            .collect();
        let value = |ids: &[usize]| {
            let mut prev = n;
            let mut hits = 0;
            for &i in ids {
                hits += reuse[prev][i];
                prev = i;
            }
            hits
        };
        let mut ids = (0..n).collect::<Vec<_>>();
        let (best, count) = exhaustive(&mut ids, &reuse, n);
        let warm = value(&order(words, prior));
        ids.sort_by_key(|&i| &words[i]);
        let lex = value(&ids);
        assert_eq!(warm, best, "DFS {words:?} {prior:?}");
        assert_eq!(best, upper(words, prior), "bound {words:?} {prior:?}");
        if prior.is_empty() {
            assert_eq!(lex, best);
        }
        self.tests += 1;
        self.perms += count;
        self.lex_loss += usize::from(lex < best);
        self.max_loss = self.max_loss.max(best - lex);
        self.total_best += best;
        self.total_lex += lex;
        self.total_input += words.iter().map(Vec::len).sum::<usize>();
    }
    fn report(&self, group: &str) {
        println!("B {group} cases={} permutations={} plain_losses={} largest_loss={} input={} plain_reused={} dfs_reused={} all_optimal=true",
            self.tests, self.perms, self.lex_loss, self.max_loss, self.total_input, self.total_lex, self.total_best);
    }
}

fn prefix_test() {
    let mut universe = Vec::new();
    for depth in 0..=3 {
        for bits in 0..1usize << depth {
            let mut w = vec![9];
            for j in 0..depth {
                w.push(21 + ((bits >> j) & 1));
            }
            universe.push(w);
        }
    }
    let (mut cold, mut warm) = (Schedules::default(), Schedules::default());
    for a in 0..15 {
        for b in a..15 {
            for c in b..15 {
                for d in c..15 {
                    let words = [a, b, c, d].map(|i| universe[i].clone());
                    cold.check(&words, &[]);
                    for old in &universe {
                        warm.check(&words, old);
                    }
                }
            }
        }
    }
    assert_eq!((cold.tests, warm.tests), (3060, 45900));
    cold.report("cold4");
    warm.report("warm4");
    let mut rng = Rng(2026122402);
    let mut random = Schedules::default();
    let mut cases = BTreeSet::new();
    let mut make = || {
        let mut w = vec![9];
        for _ in 0..(2 + rng.next() % 13) {
            w.push(51 + (rng.next() % 3) as usize);
        }
        w
    };
    for _ in 0..32 {
        let prior = make();
        let words: Vec<_> = (0..7).map(|_| make()).collect();
        assert!(cases.insert((prior.clone(), words.clone())));
        random.check(&words, &prior);
    }
    random.report("warm7");
}

// The last halfword contains the magnitude before division, not a BF16 scale.
type Packed = [u32; 18];
fn pack(raw: &[u8], peak: u16) -> Packed {
    let mut v = [0u8; 72];
    v[..70].copy_from_slice(raw);
    v[70..].copy_from_slice(&peak.to_le_bytes());
    std::array::from_fn(|i| u32::from_le_bytes(v[i * 4..i * 4 + 4].try_into().unwrap()))
}
fn code(row: &Packed, i: usize) -> usize {
    let (w, r) = (7 * i / 32, 7 * i % 32);
    let mut v = row[w] >> r;
    if r > 25 {
        v |= row[w + 1] << (32 - r);
    }
    (v & 127) as usize
}
fn scale_of(peak: u16) -> f32 {
    if peak == 0 {
        1.0
    } else {
        from_bf(peak) / 63.0
    }
}
fn direct(peak: u16) -> Option<Products<128>> {
    let e = (peak >> 7) as u32;
    if !(7..=253).contains(&e) {
        return None;
    }
    let bias = (e << 23).wrapping_sub(135 << 23);
    Some(Products {
        row: &V_PRODUCTS[usize::from(peak & 127)],
        bias,
    })
}
fn decode(tab: &Option<Products<128>>, peak: u16, q: usize) -> f32 {
    match tab {
        Some(t) => t.value(q),
        None => (q as i32 - 63) as f32 * scale_of(peak),
    }
}

fn check_row(xs: &[f32; HEAD]) -> u16 {
    let mut old = [0; 74];
    put(&mut old, xs, 7);
    let mut reference = [0.0; HEAD];
    get(&old, 7, &mut reference);
    let peak = xs.iter().map(|&x| to_bf(x) & 0x7fff).max().unwrap();
    let new = pack(&old[4..], peak);
    let retrieved = (new[17] >> 16) as u16;
    assert_eq!(peak, retrieved);
    assert_eq!(&scale_of(retrieved).to_le_bytes(), &old[..4]);
    let lut = direct(retrieved);
    for (i, &v) in reference.iter().enumerate() {
        let q = code(&new, i);
        assert!(q <= 126);
        assert_eq!(
            v.to_bits(),
            decode(&lut, retrieved, q).to_bits(),
            "peak={peak} i={i} q={q}"
        );
    }
    peak
}

fn pack_test() {
    assert_eq!((HEAD, CTX, LAYERS, GROUPS), (80, 2048, 24, 8));
    assert_eq!(
        (
            width(8),
            width(7),
            size_of::<Packed>(),
            align_of::<Packed>()
        ),
        (84, 74, 72, 4)
    );
    for i in 0..HEAD {
        for q in 0u8..=127 {
            let mut raw = [0u8; 70];
            for (j, b) in raw.iter_mut().enumerate() {
                *b = (37 * j + 97 * i + q as usize) as u8;
            }
            for k in 0..7 {
                let pos = i * 7 + k;
                let mask = 1u8 << (pos % 8);
                raw[pos / 8] = (raw[pos / 8] & !mask) | (((q >> k) & 1) << (pos % 8));
            }
            let v = pack(&raw, 0x3f82);
            assert_eq!(code(&v, i), q as usize);
            assert_eq!(v[17] >> 16, 0x3f82);
        }
    }
    let (mut direct_peaks, mut comparisons) = (0, 0);
    for p in 0u16..=0x7f7f {
        let lut = direct(p);
        let original_scale = if p == 0 { 1.0 } else { from_bf(p) / 63.0 };
        direct_peaks += usize::from(lut.is_some());
        for q in 0..=126 {
            let gold = (q as i32 - 63) as f32 * original_scale;
            assert_eq!(gold.to_bits(), decode(&lut, p, q).to_bits(), "p={p} q={q}");
            comparisons += 1;
        }
        let mut xs = std::array::from_fn(|i| {
            let x = from_bf((i * p as usize / HEAD) as u16);
            if i % 2 == 1 {
                -x
            } else {
                x
            }
        });
        xs[p as usize % HEAD] = if p & 1 == 1 { -from_bf(p) } else { from_bf(p) };
        assert_eq!(check_row(&xs), p);
    }
    let mut rng = Rng(2026122403);
    for _ in 0..256 {
        let xs = std::array::from_fn(|_| rng.next() as i32 as f32 / 16777216.0);
        check_row(&xs);
    }
    let rows = GROUPS * CTX * LAYERS;
    println!("C peaks=32640 table={direct_peaks} fallback={} products={comparisons} packed_fields={} rows={} elements={} crossing={} pool_old={} pool_new={}",
        32640 - direct_peaks, HEAD * 128, 32640+256, (32640+256)*HEAD, (0..HEAD).filter(|i| 7*i%32>25).count(),
        rows*(84+74), rows*(84+72));
}

fn gt(a: f32, b: f32, comparisons: &mut usize) -> bool {
    *comparisons += 1;
    a > b
}
fn reordered(logits: &[f32]) -> (Prediction, usize) {
    let mut p = Prediction {
        best: 0,
        score: f32::NEG_INFINITY,
        second: 0,
        runner: f32::NEG_INFINITY,
    };
    let mut comparisons = 0;
    for (id, &v) in logits.iter().enumerate() {
        if gt(v, p.runner, &mut comparisons) {
            if gt(v, p.score, &mut comparisons) {
                p.runner = p.score;
                p.second = p.best;
                p.score = v;
                p.best = id;
            } else {
                p.runner = v;
                p.second = id;
            }
        }
    }
    (p, comparisons)
}

#[derive(Default)]
struct Summary {
    cases: usize,
    old: usize,
    new: usize,
    lo: isize,
    hi: isize,
}
impl Summary {
    fn compare(&mut self, xs: &[f32]) {
        assert!(xs.iter().all(|x| x.is_finite()));
        let (p, i) = reference(xs);
        let (q, j) = reordered(xs);
        let bits = |a: Prediction| (a.best, a.score.to_bits(), a.second, a.runner.to_bits());
        assert_eq!(bits(p), bits(q));
        let saved = i as isize - j as isize;
        if self.cases == 0 {
            self.lo = saved;
            self.hi = saved;
        }
        self.lo = self.lo.min(saved);
        self.hi = self.hi.max(saved);
        self.cases += 1;
        self.old += i;
        self.new += j;
    }
    fn report(&self, name: &str) {
        println!(
            "D {name} cases={} old={} new={} saved_range={}..{} reduction_pct={:.4}",
            self.cases,
            self.old,
            self.new,
            self.lo,
            self.hi,
            100.0 * (1.0 - self.new as f64 / self.old as f64)
        );
    }
}

fn top_test() {
    let mut small = Summary::default();
    for n in 2..=8 {
        for mut b in 0..(1u32 << (2 * n)) {
            let xs: Vec<f32> = (0..n)
                .map(|_| {
                    let x = [-1.0, -0.0, 0.0, 1.0][(b & 3) as usize];
                    b >>= 2;
                    x
                })
                .collect();
            small.compare(&xs);
        }
    }
    small.report("small");
    const N: usize = 102400;
    let mut rng = Rng(2026122404);
    for (k, name) in ["asc", "desc", "equal", "alternating", "wide", "tied"]
        .iter()
        .enumerate()
    {
        let mut summary = Summary::default();
        for _ in 0..(if k < 4 { 1 } else { 8 }) {
            let xs: Vec<f32> = (0..N)
                .map(|i| match k {
                    0 => i as f32,
                    1 => -(i as f32),
                    2 => 1.0,
                    3 => (i % 2) as f32,
                    4 => (rng.next() >> 8) as f32,
                    5 => (rng.next() % 16) as f32,
                    _ => unreachable!(),
                })
                .collect();
            summary.compare(&xs);
        }
        summary.report(name);
        if k == 0 {
            assert!(summary.new > summary.old);
        }
        if k >= 4 {
            assert!(summary.new < summary.old);
        }
    }
}

fn main() {
    tokenizer::test();
    prefix_test();
    pack_test();
    top_test();
    println!("PASS A/B/C/D");
}

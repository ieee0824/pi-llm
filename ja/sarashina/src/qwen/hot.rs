//! Optional approximate shortlist. The confidence threshold is empirical.
//! Never used for sampling, the first prediction or the scalar/CPU path.
use super::{Matrix, D};
use crate::{net::Prediction, sfm::u32at, text::PIECES, CTX};
#[cfg(any(feature = "qwen-ranked", feature = "qwen-bands"))]
#[path = "scores.rs"]
mod scores;
pub(crate) const BASE: usize = 6144;
const FIXED: usize = BASE
    + if cfg!(feature = "qwen-screen") {
        512
    } else {
        0
    };
const CAP: usize = FIXED + CTX;
#[cfg(feature = "qwen-screen")]
const IDS: &[u8; 4 * FIXED] = include_bytes!(concat!(env!("SARA_ASSETS"), "/gate-6144.bin"));
#[cfg(not(feature = "qwen-screen"))]
const IDS: &[u8; 4 * BASE] = include_bytes!(concat!(env!("SARA_ASSETS"), "/freq-6144.bin"));
const WORDS: usize = PIECES.div_ceil(32);
#[repr(C, align(64))]
pub(crate) struct Index {
    weights: [u8; CAP * D * 5 / 8],
    ids: [u32; CAP],
    pub(super) fixed: [u32; WORDS],
    #[cfg(feature = "qwen-rescue")]
    pub(super) search: super::rescue::Search,
    seen: [u32; WORDS],
    used: usize,
    pub(crate) served: usize,
    pub(crate) tried: usize,
    #[cfg(feature = "qwen-recheck")]
    pub(crate) rechecked: usize,
    #[cfg(feature = "qwen-penalty")]
    pub(crate) penalty: [crate::net::penalty::Mask; 2],
}
impl Index {
    fn put(&mut self, m: Matrix<'_>, id: usize) {
        assert!(id < PIECES);
        let mask = 1u32 << (id % 32);
        if self.seen[id / 32] & mask != 0 {
            return;
        }
        self.seen[id / 32] |= mask;
        let r = self.used;
        self.ids[r] = id as u32;
        for g in 0..D / 32 {
            let base = (r / 64 * (D / 32) + g) * 1280 + (r % 64) * 4;
            for j in 0..4 {
                let a = m.word(id, 32 * g + 8 * j);
                let b = base + 256 * j;
                self.weights[b..b + 4].copy_from_slice(&m.codes[a..a + 4]);
            }
            self.weights[base + 1024..base + 1028].copy_from_slice(&m.scale(id, g).to_le_bytes());
        }
        self.used += 1;
    }
    pub(crate) fn prepare(&mut self, file: &[u8]) {
        self.seen.fill(0);
        #[cfg(feature = "qwen-rescue")]
        {
            self.search.ready = false;
        }
        self.used = 0;
        let m = Matrix::read(&mut &file[64..], super::VOCAB, D);
        for i in 0..FIXED {
            if i % 32 == 0 {
                crate::service();
            }
            let id = u32at(IDS, i * 4) as usize;
            self.put(m, id);
            assert!(self.used == i + 1);
            if i + 1 == BASE {
                self.fixed.copy_from_slice(&self.seen);
            }
        }
        self.clear();
    }
    pub(crate) fn clear(&mut self) {
        self.tried = 0;
        #[cfg(feature = "qwen-recheck")]
        {
            self.rechecked = 0;
        }
        #[cfg(feature = "qwen-rescue")]
        {
            self.search.times = [0; 5];
        }
        self.served = 0;
        self.used = 0;
    }
    pub(crate) fn add(&mut self, file: &[u8], ids: &[usize]) {
        if self.used == 0 {
            self.used = FIXED;
            self.seen.copy_from_slice(&self.fixed);
        }
        let m = Matrix::read(&mut &file[64..], super::VOCAB, D);
        for (i, &id) in ids.iter().enumerate() {
            if i % 32 == 31 {
                crate::service();
            }
            self.put(m, id);
        }
    }
    #[cfg(feature = "qwen-rescue")]
    pub(crate) fn search_stats(&self) -> (u32, [u32; 5], [u32; 2]) {
        (self.search.build_us, self.search.times, self.search.test)
    }
    fn best(&self, y: &[f32]) -> Prediction {
        let mut p = Prediction {
            best: usize::MAX,
            second: usize::MAX,
            score: f32::NEG_INFINITY,
            runner: f32::NEG_INFINITY,
        };
        #[cfg(feature = "qwen-ranked")]
        {
            scores::rank(&mut p, &y[..BASE], &self.ids[..BASE]);
            scores::rank(&mut p, &y[FIXED..self.used], &self.ids[FIXED..self.used]);
        }
        #[cfg(not(feature = "qwen-ranked"))]
        for i in (0..BASE).chain(FIXED..self.used) {
            let (token, v) = (self.ids[i], y[i]);
            let id = token as usize;
            if v > p.score || v == p.score && id < p.best {
                p.second = p.best;
                p.runner = p.score;
                p.best = id;
                p.score = v;
            } else if v > p.runner || v == p.runner && id < p.second {
                p.second = id;
                p.runner = v;
            }
        }
        p
    }
    #[cfg(all(feature = "qwen-guard", any(test, not(feature = "qwen-recheck"))))]
    fn accept(&self, p: &Prediction, scores: &[f32]) -> bool {
        self.margin(p, scores) > 0.
    }
    #[cfg(feature = "qwen-guard")]
    fn margin(&self, p: &Prediction, scores: &[f32]) -> f32 {
        // The five bands depend only on the fixed vocabulary rank. The
        // appended prompt words can win but do not affect band moments.
        const DATA: &[u8; 72] = include_bytes!(concat!(env!("SARA_ASSETS"), "/risk.bin"));
        let w = |k| f32::from_bits(u32at(DATA, k * 4usize));
        let mut f = [0.; 16];
        f[0] = p.score;
        f[1] = p.score - p.runner;
        let mut next = 3;
        for (lo, hi) in [
            (0, 256),
            (256, 1536),
            (1536, 3072),
            (3072, BASE),
            (BASE, FIXED),
        ] {
            #[cfg(feature = "qwen-bands")]
            let (sum, sq, peak) = scores::moments(&scores[lo..hi]);
            #[cfg(not(feature = "qwen-bands"))]
            let (sum, sq, peak) = {
                let mut sum = 0f64;
                let mut sq = 0f64;
                let mut peak = f32::NEG_INFINITY;
                for &v in &scores[lo..hi] {
                    let x = v as f64;
                    sum += x;
                    sq += x * x;
                    if v > peak {
                        peak = v
                    }
                }
                (sum, sq, peak)
            };
            let len = (hi - lo) as f64;
            let mean = sum / len;
            f[next] = p.score - mean as f32;
            f[next + 1] = crate::net::guard_sqrt((sq / len - mean * mean).max(1e-9));
            next += 2;
            if lo == BASE {
                f[2] = p.score - peak
            } else if lo != 0 {
                f[next] = p.score - peak;
                next += 1;
            }
        }
        let mut score = w(0);
        for (i, x) in f.into_iter().enumerate() {
            score += x * w(i + 1)
        }
        if score.is_finite() {
            let margin = score - w(17);
            // The recall experiment skips the hot-only exit. Negative
            // margins retain exactly the same full-vocabulary fallback.
            if cfg!(feature = "qwen-recall") {
                margin.min(0.)
            } else {
                margin
            }
        } else {
            f32::NEG_INFINITY
        }
    }
    #[cfg(not(feature = "qwen-guard"))]
    fn accept(&self, p: &Prediction, scores: &[f32]) -> bool {
        #[cfg(not(feature = "qwen-screen"))]
        {
            let _ = scores;
            p.score >= 24.0 && p.score - p.runner >= 0.25
        }
        #[cfg(feature = "qwen-screen")]
        {
            if p.score >= 24.1 {
                return true;
            }
            let mut max = f32::NEG_INFINITY;
            let mut sum = 0f32;
            let mut sq = 0f32;
            for &s in &scores[BASE..FIXED] {
                sum += s;
                sq += s * s;
                if s > max {
                    max = s
                }
            }
            let mean = sum * (1. / 512.);
            let variance = (sq * (1. / 512.) - mean * mean).max(1e-9);
            let gap = p.score - mean;
            if (gap > 0. && gap * gap >= 10.5 * 10.5 * variance)
                || (gap >= 16.25 && (gap - 16.25) * (gap - 16.25) >= 16. * variance)
            {
                return true;
            }
            let bound = p.score - 9.5;
            max <= bound && scores[1536..3072].iter().all(|&x| x <= bound)
        }
    }
    #[cfg(all(target_os = "none", feature = "qwen-penalty"))]
    fn correct_full(
        &self,
        embed: Matrix<'_>,
        x: &[f32],
        y: &mut [f32],
        row: usize,
        raw: Prediction,
    ) -> Option<Prediction> {
        let mask = &self.penalty[row];
        if !mask.needs_dense(&raw) {
            return Some(raw);
        }
        // The GPU reduction retained only the top two per lane. Recover
        // all original scores before applying penalties and ranking again.
        embed.head(x, y)?;
        mask.dense(0, &mut y[..PIECES]);
        Some(Prediction::ranked(&y[..PIECES]))
    }
    #[cfg(all(target_os = "none", feature = "qwen-rescue"))]
    fn rescan(
        &self,
        embed: Matrix<'_>,
        x: &[f32],
        y: &mut [f32],
        _row: usize,
    ) -> Option<Prediction> {
        let raw = embed.greedy_head(x, y)?;
        #[cfg(feature = "qwen-penalty")]
        return self.correct_full(embed, x, y, _row, raw);
        #[cfg(not(feature = "qwen-penalty"))]
        Some(raw)
    }
    #[cfg(all(target_os = "none", feature = "qwen-join"))]
    pub(crate) fn joint(
        &mut self,
        embed: Matrix<'_>,
        choice: usize,
        x: &[f32],
        y: &mut [f32],
        #[cfg(feature = "qwen-mask-overlap")] repeat: (crate::net::penalty::Rule, &[usize]),
    ) -> Option<[Prediction; 2]> {
        if self.used == 0 || self.seen[choice / 32] & (1 << (choice % 32)) == 0 {
            #[cfg(feature = "qwen-penalty")]
            {
                #[cfg(feature = "qwen-mask-overlap")]
                self.penalty[1].prepare(repeat.0, repeat.1, Some(choice));
                let [a, b] = embed.double_head(x, y)?;
                let a = self.correct_full(embed, &x[..D], y, 0, a)?;
                let b = if a.best == choice {
                    self.correct_full(embed, &x[D..], y, 1, b)?
                } else {
                    b
                };
                return Some([a, b]);
            }
            #[cfg(not(feature = "qwen-penalty"))]
            return embed.double_head(x, y);
        }
        self.tried += 2;
        #[cfg(not(feature = "qwen-rescue"))]
        let full = |x: &[f32], y: &mut [f32]| {
            #[cfg(feature = "qwen-rank")]
            return embed.greedy_head(x, y);
            #[cfg(not(feature = "qwen-rank"))]
            embed.head(x, y)
        };
        let n = self.used.next_multiple_of(128);
        let m = Matrix::read(&mut &self.weights[..], n, D);
        // No sampled token or provisional score is read by this callback.
        // The CPU owns both masks until the GPU has finished writing y.
        if let Err(e) = m.gpu(x, 2, y, n, false, || {
            #[cfg(feature = "qwen-mask-overlap")]
            self.penalty[1].prepare(repeat.0, repeat.1, Some(choice));
        }) {
            super::fail(e);
            return None;
        }
        #[cfg(feature = "qwen-penalty")]
        for (mask, scores) in self.penalty.iter().zip(y.chunks_exact_mut(n)) {
            mask.indexed(&self.ids[..self.used], scores);
        }
        let a = self.best(&y[..n]);
        let b = self.best(&y[n..2 * n]);
        #[cfg(feature = "qwen-recheck")]
        let (fa, fb, all_a, all_b) = {
            let x = self.margin(&a, &y[..n]);
            let z = self.margin(&b, &y[n..2 * n]);
            (x > 0., z > 0., x < -10., z < -10.)
        };
        #[cfg(not(feature = "qwen-recheck"))]
        let (fa, fb) = (self.accept(&a, &y[..n]), self.accept(&b, &y[n..2 * n]));
        #[cfg(all(feature = "qwen-rescue", not(feature = "qwen-recheck")))]
        let (all_a, all_b) = (false, false);
        #[cfg(feature = "qwen-rescue")]
        {
            let mut p = [a, b];
            let both = !fa && !fb && !all_a && !all_b && p[0].best == choice;
            let expand = |v: &mut super::rescue::Search,
                          x: &[f32],
                          y: &mut [f32],
                          p: &mut [Prediction],
                          _row: usize| {
                if let Err(e) = v.expand(
                    embed,
                    x,
                    y,
                    p,
                    #[cfg(feature = "qwen-penalty")]
                    &self.penalty[_row..],
                ) {
                    super::fail(e);
                    return None;
                }
                Some(())
            };
            if both {
                expand(&mut self.search, x, y, &mut p, 0)?;
            } else {
                if fa {
                    self.served += 1
                } else if all_a {
                    #[cfg(feature = "qwen-recheck")]
                    {
                        self.rechecked += 1;
                    }
                    p[0] = self.rescan(embed, &x[..D], y, 0)?;
                } else {
                    expand(&mut self.search, &x[..D], y, &mut p[..1], 0)?
                }
                if p[0].best == choice {
                    if fb {
                        self.served += 1
                    } else if all_b {
                        #[cfg(feature = "qwen-recheck")]
                        {
                            self.rechecked += 1;
                        }
                        p[1] = self.rescan(embed, &x[D..], y, 1)?;
                    } else {
                        expand(&mut self.search, &x[D..], y, &mut p[1..], 1)?
                    }
                }
            }
            return Some(p);
        }
        #[cfg(not(feature = "qwen-rescue"))]
        {
            let (mut a, mut b) = (a, b);
            if !fa && !fb && (!cfg!(feature = "qwen-guard") || a.best == choice) {
                return embed.double_head(x, y);
            }
            if fa {
                self.served += 1
            } else {
                a = full(&x[..D], y)?
            }
            // On rejection the second result is unreachable. It cannot affect
            // the chosen first token or any later activation.
            if a.best == choice {
                if fb {
                    self.served += 1
                } else {
                    b = full(&x[D..], y)?
                }
            }
            Some([a, b])
        }
    }
    #[cfg(target_os = "none")]
    pub(crate) fn query(
        &mut self,
        _embed: Matrix<'_>,
        x: &[f32],
        y: &mut [f32],
    ) -> Option<Prediction> {
        if self.used == 0 || !super::active() {
            return None;
        }
        self.tried += 1;
        let n = self.used.next_multiple_of(128);
        let m = Matrix::read(&mut &self.weights[..], n, D);
        if let Err(e) = m.gpu(x, 1, y, n, false, || {}) {
            super::fail(e);
            return None;
        }
        #[cfg(feature = "qwen-penalty")]
        self.penalty[0].indexed(&self.ids[..self.used], y);
        let p = self.best(y);
        #[cfg(feature = "qwen-recheck")]
        let confident = {
            let margin = self.margin(&p, y);
            if margin < -10. {
                self.rechecked += 1;
                return self.rescan(_embed, x, y, 0);
            }
            margin > 0.
        };
        #[cfg(not(feature = "qwen-recheck"))]
        let confident = self.accept(&p, y);
        if confident {
            self.served += 1;
            return Some(p);
        }
        #[cfg(feature = "qwen-rescue")]
        {
            let mut pair = [p];
            if let Err(e) = self.search.expand(
                _embed,
                x,
                y,
                &mut pair,
                #[cfg(feature = "qwen-penalty")]
                &self.penalty,
            ) {
                super::fail(e);
                return None;
            }
            let [p] = pair;
            return Some(p);
        }
        #[cfg(not(feature = "qwen-rescue"))]
        None
    }
}
#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn index_matches_real_rows_and_resets() {
        let Some(path) = std::env::var_os("QWEN_VERIFY_MODEL") else {
            return;
        };
        let mut file = std::fs::read(path).unwrap();
        let mut storage = Box::<crate::net::Network>::new_uninit();
        let mut net = unsafe {
            storage.as_mut_ptr().write_bytes(0, 1);
            storage.assume_init()
        };
        net.reorder_model(&mut file, false);
        let idx = &mut net.index;
        idx.add(&file, &[12345, 12345, 45, 150001, 0, PIECES - 1]);
        let count = idx.used;
        idx.add(&file, &[12345, 45]);
        assert_eq!(count, idx.used);
        let full = Matrix::read(&mut &file[64..], super::super::VOCAB, D);
        let part = Matrix::read(&mut &idx.weights[..], count.next_multiple_of(128), D);
        let mut a = [0f32; D];
        let mut b = [0f32; D];
        for (j, &id) in idx.ids[..count].iter().enumerate() {
            full.extract(id as usize, &mut a);
            part.extract(j, &mut b);
            assert_eq!(a, b)
        }
        let tie = idx.best(&vec![1.; count]);
        assert_eq!((tie.best, tie.second), (0, 1));
        assert!(!idx.accept(&tie, &vec![1.; count]));
        idx.clear();
        idx.add(&file, &[0, 1]);
        assert_eq!(idx.used, FIXED);
        #[cfg(feature = "qwen-screen")]
        {
            // The background probes cannot win. If a probe also occurs in
            // this prompt, add a separate, rankable copy exactly once.
            let probe = idx.ids[BASE] as usize;
            let mut scores = vec![0.; FIXED + 1];
            scores[BASE] = 1000.;
            assert_ne!(idx.best(&scores).best, probe);
            idx.add(&file, &[probe, probe]);
            assert_eq!(idx.used, FIXED + 1);
            scores[FIXED] = 5.;
            assert_eq!(idx.best(&scores).best, probe);
            idx.clear();
            idx.add(&file, &[1]);
            assert_eq!(idx.used, FIXED);
            assert_ne!(idx.best(&scores).best, probe);
        }
        #[cfg(feature = "qwen-guard")]
        {
            let data = include_bytes!(concat!(env!("SARA_ASSETS"), "/risk.bin"));
            for i in 0..18 {
                assert!(f32::from_bits(u32at(data, i * 4)).is_finite());
            }
        }
    }
}

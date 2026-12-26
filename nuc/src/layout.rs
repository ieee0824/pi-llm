//! A placement experiment, not a claim about the actual IMC. Only the guest
//! runs the address selectors. The backing store can be ordinary host RAM in tests.
use crate::{
    accel::Matrix,
    net::{D, F, KV, VOCAB},
};
use alloc::vec;
use alloc::vec::Vec;
use core::sync::atomic::{AtomicU32, AtomicUsize, Ordering};

const LINE: usize = 64;
const CODES: usize = F * D / 2;
pub const BYTES: usize = F * D * 5 / 8;
pub const LINES: usize = BYTES / LINE;
pub const ROWS: usize = F;
const HALF: usize = LINES / 2;
const HALF_CODES: usize = CODES / 2 / LINE;
const QKV: usize = D + 2 * KV;
// Header, tied embeddings, final norm, two layer norms, QKV bias, QKV and O.
pub const OFFSET: usize = 64 + VOCAB * D * 5 / 8 + (3 * D + QKV) * 4 + (QKV + D) * D * 5 / 8;
const _: () =
    assert!(OFFSET.is_multiple_of(LINE) && HALF.is_multiple_of(8) && HALF_CODES.is_multiple_of(8));

#[derive(Copy, Clone, Debug, Eq, PartialEq)]
pub enum Rule {
    Linear,
    Bit6,
    Xor8,
}

impl Rule {
    fn owner(self, a: usize, line: usize) -> usize {
        match self {
            Self::Linear => usize::from(line >= HALF),
            Self::Bit6 => (a >> 6) & 1,
            Self::Xor8 => ((a >> 8) ^ (a >> 10) ^ (a >> 11) ^ (a >> 17)) & 1,
        }
    }
}

/// Move complete 64-byte lines. In QW41 the two halves of the *code* plane
/// precede both halves of the *scale* plane. Keep both parts with their rows.
fn source_line(worker: usize, i: usize) -> usize {
    if i < HALF_CODES {
        worker * HALF_CODES + i
    } else {
        2 * HALF_CODES + worker * (HALF - HALF_CODES) + i - HALF_CODES
    }
}

pub struct Placement<'a> {
    // The target slices need not be adjacent or share a RAM backend.
    slots: Vec<Option<&'a [u8; LINE]>>,
    pub bit6: usize,
    pub xor8: usize,
}

pub fn place<'a>(
    source: &[u8],
    target: &'a mut [u8],
    rule: Rule,
) -> Result<Placement<'a>, &'static str> {
    if target.len() != BYTES {
        return Err("layout buffer");
    }
    let (lo, hi) = target.split_at_mut(BYTES / 2);
    place_parts(source, lo, hi, rule)
}

pub fn place_parts<'a>(
    source: &[u8],
    first: &'a mut [u8],
    second: &'a mut [u8],
    rule: Rule,
) -> Result<Placement<'a>, &'static str> {
    if source.len() != BYTES
        || [&*first, &*second]
            .iter()
            .any(|b| b.len() != BYTES / 2 || !(b.as_ptr() as usize).is_multiple_of(LINE))
    {
        return Err("layout buffer");
    }
    let mut slots: Vec<Option<&[u8; LINE]>> = vec![None; LINES];
    let mut used = [0; 2];
    let mut bit6 = 0;
    let mut xor8 = 0;
    for (dest, line) in first
        .as_chunks_mut::<LINE>()
        .0
        .iter_mut()
        .chain(second.as_chunks_mut::<LINE>().0)
        .enumerate()
    {
        let addr = line.as_ptr() as usize;
        let worker = rule.owner(addr, dest);
        if used[worker] >= HALF {
            return Err("layout imbalance");
        }
        let src = source_line(worker, used[worker]);
        used[worker] += 1;
        if slots[src].is_some() {
            return Err("duplicate line");
        }
        line.copy_from_slice(&source[src * LINE..][..LINE]);
        slots[src] = Some(line);
        bit6 += usize::from(Rule::Bit6.owner(addr, dest) == worker);
        xor8 += usize::from(Rule::Xor8.owner(addr, dest) == worker);
    }
    // Read the entire image back in source order, including all scales.
    for (bytes, &slot) in source.as_chunks::<LINE>().0.iter().zip(&slots) {
        if Some(bytes) != slot {
            return Err("layout readback");
        }
    }
    Ok(Placement { slots, bit6, xor8 })
}

fn input(i: usize) -> f32 {
    ((37 * i % 251) as i32 - 125) as f32 / 128.0
}

pub fn fixed_input() -> [f32; D] {
    core::array::from_fn(input)
}

pub fn reference(gate: &[u8]) -> Vec<f32> {
    let mut src = gate;
    let m = Matrix::read(&mut src, F, D);
    let x = fixed_input();
    let mut answer = vec![0.; F];
    m.apply(&x, &mut answer);
    answer
}

/// Tags let the independent Mac reader catch a shared offset or decoding error.
pub fn checksums(gate: &[u8], rows: &[f32]) -> (u32, u32) {
    use crate::checksum::crc32;
    (
        crc32(0, gate),
        rows.iter().fold(0, |crc, x| crc32(crc, &x.to_le_bytes())),
    )
}

impl Placement<'_> {
    fn byte(&self, offset: usize) -> u8 {
        self.slots[offset / LINE].unwrap()[offset % LINE]
    }

    // Independent direct lookup: no reconstruction into a contiguous matrix
    // before the multiply. The scale and the 4-bit code both come from guest RAM.
    fn row(&self, r: usize, weights: &mut [f32; D]) {
        for group in 0..D / 32 {
            let off = CODES + (r * (D / 32) + group) * 4;
            let scale = f32::from_le_bytes(core::array::from_fn(|i| self.byte(off + i)));
            for j in 0..32 {
                let c = group * 32 + j;
                let index = r / 16 * (8 * D) + (c / 8) * LINE + (r % 16) * 4 + c % 4;
                let code = (self.byte(index) >> (c & 4)) & 15;
                weights[c] = (code as i32 - 8) as f32 * scale;
            }
        }
    }
}

/// Two worker tickets. The BSP allocates and validates; APs take only one
/// ticket each and never call firmware, allocate, or read each other's rows.
pub struct Split<'a> {
    placement: Placement<'a>,
    input: &'a [f32],
    next: AtomicUsize,
    done: AtomicUsize,
    output: Vec<AtomicU32>,
}

impl<'a> Split<'a> {
    pub fn new(placement: Placement<'a>, input: &'a [f32]) -> Self {
        let n = input.len() / D;
        assert!(n > 0 && n <= crate::BATCH && n * D == input.len());
        Self {
            placement,
            input,
            next: AtomicUsize::new(0),
            done: AtomicUsize::new(0),
            output: (0..n * F).map(|_| AtomicU32::new(0)).collect(),
        }
    }
    pub fn worker(&self) {
        let worker = self.next.fetch_add(1, Ordering::Relaxed);
        if worker >= 2 {
            return;
        }
        let mut weights = [0.0f32; D];
        for r in worker * F / 2..(worker + 1) * F / 2 {
            self.placement.row(r, &mut weights);
            for (x, y) in self
                .input
                .as_chunks::<D>()
                .0
                .iter()
                .zip(self.output.as_chunks::<F>().0)
            {
                let mut sum = 0.0f64;
                for i in 0..D {
                    sum += weights[i] as f64 * x[i] as f64;
                }
                y[r].store((sum as f32).to_bits(), Ordering::Relaxed);
            }
        }
        self.done.fetch_or(1 << worker, Ordering::Release);
    }
    pub fn verify(&self, expected: &[f32]) -> Result<(), &'static str> {
        if self.done.load(Ordering::Acquire) != 3 {
            return Err("worker incomplete");
        }
        if expected.len() != self.output.len()
            || self
                .output
                .iter()
                .zip(expected)
                .any(|(x, &y)| !y.is_finite() || x.load(Ordering::Relaxed) != y.to_bits())
        {
            return Err("gate output");
        }
        Ok(())
    }

    /// Only publish completed, bit-identical worker results to the next layer.
    pub fn publish(self, gate: &mut [f32]) -> Result<(), &'static str> {
        self.verify(gate)?;
        for (y, v) in gate.iter_mut().zip(self.output) {
            *y = f32::from_bits(v.into_inner());
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn physical_split_and_readback() {
        #[repr(C, align(4096))]
        #[derive(Clone)]
        struct Page {
            _bytes: [u8; 4096],
        }
        let mut buf = vec![Page { _bytes: [0; 4096] }; BYTES.div_ceil(4096)];
        // SAFETY: contiguous initialized pages, no padding, exclusive borrow.
        let target =
            unsafe { core::slice::from_raw_parts_mut(buf.as_mut_ptr().cast::<u8>(), BYTES) };
        let mut source = vec![0u8; BYTES];
        for (i, w) in source[..CODES].iter_mut().enumerate() {
            *w = (i * 23 + i / 389) as u8;
        }
        for (i, s) in source[CODES..].chunks_exact_mut(4).enumerate() {
            s.copy_from_slice(&((i % 67 + 1) as f32 / 256.).to_le_bytes());
        }
        let mut src = source.as_slice();
        let matrix = Matrix::read(&mut src, F, D);
        let x: Vec<_> = (0..crate::BATCH * D).map(input).collect();
        let mut expected = vec![0.; crate::BATCH * F];
        matrix.apply(&x, &mut expected);
        assert_eq!(reference(&source), expected[..F]);
        for (rule, counts) in [
            (Rule::Linear, (HALF, HALF)),
            (Rule::Bit6, (LINES, HALF)),
            (Rule::Xor8, (HALF, LINES)),
        ] {
            let p = place(&source, target, rule).unwrap();
            assert_eq!((p.bit6, p.xor8), counts);
            let split = Split::new(p, &x);
            assert!(split.verify(&expected).is_err());
            std::thread::scope(|s| {
                s.spawn(|| split.worker());
                s.spawn(|| split.worker());
                s.spawn(|| split.worker());
            });
            let saved = expected[F + 7];
            expected[F + 7] = f32::from_bits(saved.to_bits() ^ 1);
            assert_eq!(split.verify(&expected), Err("gate output"));
            expected[F + 7] = saved;
            split.publish(&mut expected).unwrap();
        }
    }
}

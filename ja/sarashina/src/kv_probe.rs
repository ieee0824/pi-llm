//! Opt-in K8V7 diagnostics. No counters, sampling branches or diagnostic
//! commands are compiled into the ordinary long-context firmware.
use super::*;

pub(super) const APPEND: usize = 0;
pub(super) const ZERO: usize = 1;
pub(super) const POLL: usize = 2;
pub(super) const QK: usize = 3;
pub(super) const SOFTMAX: usize = 4;
pub(super) const PV: usize = 5;
pub(super) const KGET: usize = 6;
pub(super) const VGET: usize = 7;

#[derive(Default)]
pub(super) struct Trace<const MODE: u8> {
    pub(super) us: [u32; 8],
    last: u32,
    salt: usize,
}

pub(super) trait Measure {
    fn begin(&mut self);
    fn mark(&mut self, phase: usize);
    fn sample(&self, group: usize, t: usize) -> Option<u32>;
    fn stop(&mut self, phase: usize, start: Option<u32>);
}

#[inline(always)]
pub(super) fn stamp() -> u32 {
    #[cfg(target_os = "none")]
    {
        use core::sync::atomic::{compiler_fence, Ordering};
        compiler_fence(Ordering::SeqCst);
        let t = crate::accel::tick();
        compiler_fence(Ordering::SeqCst);
        t
    }
    #[cfg(not(target_os = "none"))]
    {
        0
    }
}

// MODE 0 is a control with all internal clocks and branches compiled out.
// MODE 1 is used for ordinary queries. Only MODE 2 samples individual rows.
impl<const MODE: u8> Measure for Trace<MODE> {
    #[inline(always)]
    fn begin(&mut self) {
        if MODE != 0 {
            self.last = stamp();
        }
    }
    #[inline(always)]
    fn mark(&mut self, phase: usize) {
        if MODE != 0 {
            let now = stamp();
            self.us[phase] += now.wrapping_sub(self.last);
            self.last = now;
        }
    }
    #[inline(always)]
    fn sample(&self, group: usize, t: usize) -> Option<u32> {
        if MODE == 2 && (t + self.salt) % GROUPS == group {
            Some(stamp())
        } else {
            None
        }
    }
    #[inline(always)]
    fn stop(&mut self, phase: usize, start: Option<u32>) {
        if let Some(start) = start {
            self.us[phase] += stamp().wrapping_sub(start);
        }
    }
}

#[cfg(target_os = "none")]
pub(super) fn fill(dest: &mut [f32], rng: &mut u32) {
    for x in dest {
        *rng = rng.wrapping_mul(1664525).wrapping_add(1013904223);
        *x = ((*rng >> 16) as i32 - 32768) as f32 * (1. / 32768.);
    }
}

#[cfg(target_os = "none")]
fn trial<const MODE: u8>(
    net: &mut Network,
    n: usize,
    end: usize,
    rep: usize,
    out: &mut impl core::fmt::Write,
) -> Result<u32, &'static str> {
    let q = &mut net.q[..n * D];
    let k = &mut net.k[..n * KV];
    let v = &mut net.v[..n * KV];
    let z = &mut net.z[..n * D];
    // RoPE changes q and k in place. Regenerate the exact inputs outside
    // every timed span, and write the same n terminal rows in all modes.
    let mut rng = 0x7243_1212;
    fill(q, &mut rng);
    fill(k, &mut rng);
    fill(v, &mut rng);
    let mut layer = Layer {
        data: Some(&mut net.cache[0].0),
        k: 8,
        v: 7,
    };
    let mut trace = Trace::<MODE> {
        salt: rep,
        ..Default::default()
    };
    let start = stamp();
    layer.compute(end - n, q, k, v, z, &mut trace);
    let us = stamp().wrapping_sub(start);
    if !z.iter().all(|x| x.is_finite()) {
        return Err("nonfinite");
    }
    // SAFETY: z is a fully initialized contiguous slice of little-endian f32.
    let bytes =
        unsafe { core::slice::from_raw_parts(z.as_ptr().cast::<u8>(), core::mem::size_of_val(z)) };
    let crc = crate::sfm::crc32(0, bytes);
    let [put, zero, poll, qk, sm, pv, kget, vget] = trace.us;
    write!(out,"KVPROBE n={n} end={end} rep={rep} mode={MODE} us={us} put={put} zero={zero} poll={poll} qk={qk} sm={sm} pv={pv} kget={kget} vget={vget} crc={crc}\r\n").map_err(|_| "output")?;
    Ok(crc)
}

// Prefix reuse has already been invalidated by infer(). No weights, clocks
// or KV capacity are changed by this benchmark. The next query starts fresh.
#[cfg(target_os = "none")]
pub(crate) fn run(net: &mut Network, out: &mut impl core::fmt::Write) -> Result<(), &'static str> {
    let mut rng = 0x127a_41d9;
    let mut row = [0.; HEAD];
    let (keys, values) = net.cache[0].0.split_at_mut(GROUPS * CTX * width(8));
    for (buf, bits) in [(keys, 8), (values, 7)] {
        for (i, packed) in buf.chunks_exact_mut(width(bits)).enumerate() {
            if i % 32 == 0 {
                crate::service();
                if crate::usb::cancelled() {
                    return Err("cancel");
                }
            }
            fill(&mut row, &mut rng);
            put(packed, &row, bits);
        }
    }
    let mut elapsed = 0u32;
    for _ in 0..8192 {
        let start = stamp();
        elapsed += stamp().wrapping_sub(start);
    }
    write!(out, "KVCAL pairs=8192 us={elapsed}\r\n").map_err(|_| "output")?;
    for end in [16, 64, 128, 192, 256, 512, 1024, 1536, 2047] {
        for n in [1, BATCH] {
            let mut expected = None;
            for rep in 0..3 {
                for step in 0..3 {
                    if crate::usb::cancelled() {
                        return Err("cancel");
                    }
                    let crc = match (rep + step) % 3 {
                        0 => trial::<0>(net, n, end, rep, out)?,
                        1 => trial::<1>(net, n, end, rep, out)?,
                        _ => trial::<2>(net, n, end, rep, out)?,
                    };
                    if *expected.get_or_insert(crc) != crc {
                        return Err("KV output mismatch");
                    }
                }
            }
        }
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn sample_exactly_one_group_per_position() {
        for salt in 0..3 {
            let sampled = Trace::<2> {
                salt,
                ..Default::default()
            };
            for t in 0..CTX {
                assert_eq!(
                    (0..GROUPS)
                        .filter(|&g| sampled.sample(g, t).is_some())
                        .count(),
                    1
                );
                assert!(Trace::<1>::default().sample(t % GROUPS, t).is_none());
                assert!(Trace::<0>::default().sample(t % GROUPS, t).is_none());
            }
        }
    }
}

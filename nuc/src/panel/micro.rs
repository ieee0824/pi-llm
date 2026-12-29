//! Fixed-size scratch matrices, never the live model. The caller cannot
//! supply pointers, work counts, or arbitrary allocation sizes.
use super::{avx, Input, Job, MatrixJob, Port, Trial, Vectors};
use alloc::{format, string::String, vec::Vec};
use core::sync::atomic::{AtomicU32, Ordering};

mod isa;
pub(super) mod smt;

pub fn capabilities() -> String {
    isa::report()
}

pub fn conversion_check() -> Check<String> {
    if !avx::wide_available() {
        return Err("ERROR input unavailable");
    }
    let mut pass = false;
    if !avx::with_wide_state(|| {
        // SAFETY: AVX512F/BW and XSAVE guard verified on this CPU.
        pass = unsafe { super::quant512::self_check() };
    }) || !pass
    {
        return Err("ERROR input check");
    }
    Ok(String::from("INPUTCHECK 24"))
}
pub use smt::{clock, contend, topology};

type Check<T> = Result<T, &'static str>;

/// BSP configuration as observed before a request. No vector contents.
pub fn state() -> Check<String> {
    let [hw, ts_em, fx, os, xcr, supported, mask, size] = avx::status()?;
    Ok(format!(
        "VSTATE {hw} {ts_em} {fx} {os} {xcr} {supported} {mask} {size}"
    ))
}

// If the BSP has a context our guard cannot manage, reserve the same AP
// for the complete benchmark. Never retry a failed computation or restore.
fn use_ap() -> Check<bool> {
    let s = avx::status()?;
    Ok(s[0] != 0 && s[6] == 0)
}

fn reserve<T>(n: usize) -> Check<Vec<T>> {
    let mut v = Vec::new();
    v.try_reserve_exact(n).map_err(|_| "ERROR micro memory")?;
    Ok(v)
}

fn next(seed: &mut u32) -> u32 {
    *seed ^= *seed << 13;
    *seed ^= *seed >> 17;
    *seed ^= *seed << 5;
    *seed
}

fn inputs(n: usize, groups: usize) -> Check<Vec<Input>> {
    let mut seed = 0xbb67_ae85;
    let mut x = reserve(n * groups)?;
    for i in 0..n * groups {
        let mut sum = 0;
        let pairs = core::array::from_fn(|j| {
            let mut value = |lane| -> i16 {
                match i % 13 {
                    0 => i16::MAX,
                    1 => i16::MIN,
                    2 => 0,
                    3 if lane == 0 => i16::MIN,
                    3 => i16::MAX,
                    4 => 1 - j as i16,
                    _ => next(&mut seed) as i16,
                }
            };
            let (a, b) = (value(0), value(1));
            sum += i32::from(a) + i32::from(b);
            i32::from(a as u16) | i32::from(b) << 16
        });
        x.push(Input {
            pairs,
            correction: 8 * sum,
            factor: 1.0 / (32767.0 + (i % 11) as f32),
        });
    }
    Ok(x)
}

fn weights(panels: usize) -> Check<Vec<u8>> {
    let mut seed = 0x6a09_e667;
    let mut data = reserve(panels * 160)?;
    for i in 0..panels {
        for _ in 0..32 {
            let x = match i % 13 {
                0 | 1 => u32::MAX,
                2 => 0x8888_8888,
                3 => 0xf00f_0ff0,
                4 => 0,
                _ => next(&mut seed),
            };
            data.extend_from_slice(&x.to_le_bytes());
        }
        for k in 0..8 {
            let f = match (i + k) % 23 {
                0 => -0.0f32,
                1 => 0.0,
                2 => 1.0,
                _ => (next(&mut seed) as i16 as f32) / 99731.0,
            };
            data.extend_from_slice(&f.to_le_bytes());
        }
    }
    Ok(data)
}

// Preserve both the signed 4-bit value and all 32 multiplier bits. The
// expanded image is temporary. It is never accepted by LOAD or SWAP.
fn expand(packed: &[u8]) -> Check<Vec<u8>> {
    let mut data = reserve(packed.len() / 160 * 288)?;
    for src in packed.chunks_exact(160) {
        for pair in 0..16 {
            for lane in 0..16 {
                let at = (pair / 4) * 32 + 2 * lane;
                let word = u16::from_le_bytes([src[at], src[at + 1]]);
                data.push((((word >> (4 * (pair % 4))) & 15) as i8 - 8) as u8);
            }
        }
        data.extend_from_slice(&src[128..]);
    }
    Ok(data)
}

struct Case {
    x: Vec<Input>,
    split: Vec<Input>,
    leading: Vec<super::Leading>,
    planes: Vec<Input>,
    w: Vec<u8>,
    reference: Vec<u32>,
    output: Vec<AtomicU32>,
    rows: usize,
    groups: usize,
    pair: bool,
}

impl Case {
    fn new(n: usize, rows: usize, groups: usize, pair: bool) -> Check<Self> {
        let length = rows * n * (1 + pair as usize);
        let mut output = reserve(length)?;
        output.resize_with(length, || AtomicU32::new(f32::NAN.to_bits()));
        let x = inputs(n, groups)?;
        let mut split = reserve(x.len())?;
        split.extend(x.iter().map(super::bytes::separate));
        let mut planes = reserve(x.len())?;
        planes.extend(x.iter().map(super::bytes::planes));
        let mut leading = Vec::new();
        super::Leading::prepare(&mut leading, &x, groups);
        let mut case = Self {
            leading,
            x,
            split,
            planes,
            w: weights((1 + pair as usize) * rows / 8 * groups)?,
            reference: reserve(length)?,
            output,
            rows,
            groups,
            pair,
        };
        {
            let job = case.job(&case.w, None);
            job.worker(); // independent SSE2 reference, including the row tails
            if !job.complete() {
                return Err("ERROR micro reference");
            }
        }
        for value in &case.output {
            let bits = value.swap(f32::NAN.to_bits(), Ordering::Relaxed);
            if !f32::from_bits(bits).is_finite() {
                return Err("ERROR micro nonfinite");
            }
            case.reference.push(bits);
        }
        Ok(case)
    }

    fn job<'a>(&'a self, w: &'a [u8], trial: Option<&'a Trial>) -> Job<'a> {
        let matrices = 1 + self.pair as usize;
        let (a, b) = w.split_at(w.len() / matrices);
        let (left, right) = self.output.split_at(self.output.len() / matrices);
        Job {
            trial,
            vectors: None,
            first: MatrixJob {
                bytes: a,
                output: left,
            },
            second: self.pair.then_some(MatrixJob {
                bytes: b,
                output: right,
            }),
            block: true,
            inputs: &self.x,
            leading: &self.leading,
            split: if trial.is_some_and(|t| t.port.byte_dot()) {
                &self.planes
            } else {
                &self.split
            },
            wide: &[],
            bytesplit: false,
            size: if trial.is_some_and(|t| t.port == Port::Expanded) {
                144
            } else {
                80
            },
            rows: self.rows,
            groups: self.groups,
            next: 0.into(),
            finished: 0.into(),
        }
    }

    // Join pairs of complete 8-row panels, including the fifth stripe
    // with the scales. The SSE2 oracle always reads the original 8 rows.
    fn join(&self) -> Check<Vec<u8>> {
        if self.rows % 16 != 0 {
            return Err("ERROR vnni rows");
        }
        let mut joined = reserve(self.w.len())?;
        let half = self.groups * 160;
        for both in self.w.chunks_exact(2 * half) {
            for i in (0..half).step_by(32) {
                joined.extend_from_slice(&both[i..i + 32]);
                joined.extend_from_slice(&both[half + i..half + i + 32]);
            }
        }
        Ok(joined)
    }

    fn run(&self, variant: Port, reps: usize) -> Check<(u64, usize, usize)> {
        let expanded;
        let w = if variant == Port::Expanded {
            expanded = expand(&self.w)?;
            &expanded
        } else if variant.zmm() {
            expanded = self.join()?;
            &expanded
        } else {
            &self.w
        };
        if use_ap()? {
            self.on_ap(variant, reps, w)
        } else {
            self.execute(variant, reps, w, None)
        }
    }

    fn on_ap(&self, port: Port, reps: usize, w: &[u8]) -> Check<(u64, usize, usize)> {
        use super::{boot, MpServices};
        use core::ffi::c_void;
        struct Call<'a> {
            case: &'a Case,
            port: Port,
            reps: usize,
            w: &'a [u8],
            result: Check<(u64, usize, usize)>,
        }
        extern "efiapi" fn execute(data: *mut c_void) {
            // SAFETY: one AP, synchronous call, exclusive access until it returns.
            let t = unsafe { &mut *data.cast::<Call<'_>>() };
            t.result = t.case.execute(t.port, t.reps, t.w, None);
        }
        let error = "ERROR micro ap";
        let handle = boot::get_handle_for_protocol::<MpServices>().map_err(|_| error)?;
        let mp = boot::open_protocol_exclusive::<MpServices>(handle).map_err(|_| error)?;
        let count = mp.get_number_of_processors().map_err(|_| error)?;
        let bsp = mp.who_am_i().map_err(|_| error)?;
        let parent = mp.get_processor_info(bsp).map_err(|_| error)?;
        let id = (0..count.total)
            .find(|&i| {
                i != bsp
                    && mp.get_processor_info(i).is_ok_and(|info| {
                        info.is_enabled()
                            && info.is_healthy()
                            && !info.is_bsp()
                            && info.location.package == parent.location.package
                            && info.location.core != parent.location.core
                    })
            })
            .ok_or(error)?;
        let mut call = Call {
            case: self,
            port,
            reps,
            w,
            result: Err(error),
        };
        mp.startup_this_ap(
            id,
            execute,
            core::ptr::from_mut(&mut call).cast(),
            None,
            None,
        )
        .map_err(|_| error)?;
        call.result
    }

    // Only execute() runs on APs. The BSP has already allocated all buffers
    // and computed each lane's SSE2 reference before starting the APs.
    fn execute(
        &self,
        variant: Port,
        reps: usize,
        w: &[u8],
        sync: Option<&smt::SyncPoint<'_>>,
    ) -> Check<(u64, usize, usize)> {
        let trial = Trial::new(variant, reps != 0);
        let vectors = Vectors::default();
        let job = self.job(w, Some(&trial));
        let rows = self.rows * (1 + self.pair as usize);
        let calls = rows.div_ceil(256);
        let mut warm = 0;
        for i in 0..=reps {
            job.restart();
            for _ in 0..calls {
                if !avx::part(&job, &vectors, None, 256) {
                    return Err("ERROR micro vector");
                }
                if vectors.broken.load(Ordering::Relaxed) {
                    return Err("ERROR micro restore");
                }
            }
            if !job.complete() {
                return Err("ERROR micro rows");
            }
            if i == 0 {
                warm = trial.ticks.load(Ordering::Relaxed);
                self.verify()?;
                if let Some(s) = sync {
                    s.begin()?;
                }
            }
        }
        if let Some(s) = sync {
            s.end();
        }
        if reps > 0 {
            self.verify()?;
        }
        let count = (reps + 1) * calls;
        let v = vectors.snapshot();
        let panels = (rows / 8) * self.groups;
        let n = self.x.len() / self.groups;
        let widths = match (variant, n % 4) {
            (p, 3) if p.triples() => [0, 0, 1, n / 4],
            _ => [n % 2, n / 2 % 2, 0, n / 4],
        };
        let expected = widths.map(|k| k * panels * (reps + 1));
        if v.entered != count
            || v.restored != count
            || v.skipped != 0
            || v.rows != rows * (reps + 1)
            || trial.snapshot() != expected
        {
            return Err("ERROR micro counters");
        }
        let ticks = trial.ticks.load(Ordering::Relaxed).wrapping_sub(warm);
        Ok((ticks, panels * reps, count))
    }

    fn verify(&self) -> Check<()> {
        for (value, &expected) in self.output.iter().zip(&self.reference) {
            if value.swap(f32::NAN.to_bits(), Ordering::Relaxed) != expected {
                return Err("ERROR micro mismatch");
            }
        }
        Ok(())
    }
}

pub fn check() -> Check<String> {
    let mut tests = 0;
    let mut values = 0;
    let mut restores = 0;
    for (n, rows, groups, pair) in [
        (1, 8, 1, false),
        (1, 72, 64, true),
        (2, 24, 2, true),
        (2, 64, 344, false),
        (3, 8, 7, true),
        (4, 264, 64, false),
        (7, 72, 3, true),
        (16, 8, 344, true),
    ] {
        let case = Case::new(n, rows, groups, pair)?;
        for variant in Port::AVX2 {
            restores += case.run(variant, 0)?.2;
            tests += 1;
            values += case.output.len();
        }
    }
    Ok(format!("MICROCHECK {tests} {values} {restores}"))
}

pub fn ffn_check() -> Check<String> {
    if !avx::vbmi_supported() {
        return Err("ERROR vbmi unavailable");
    }
    check_list("FFNCHECK", &Port::FFN)
}

pub fn pair_check() -> Check<String> {
    if !avx::vbmi_supported() {
        return Err("ERROR vbmi unavailable");
    }
    check_list("PAIRCHECK", &Port::PAIR)
}

pub fn vnni_check() -> Check<String> {
    check_list("VNNICHECK", &Port::VNNI)
}

fn check_list(tag: &str, ports: &[Port]) -> Check<String> {
    if !avx::vnni_supported() {
        return Err("ERROR vnni unavailable");
    }
    let original = avx::status()?;
    let mut tests = 0;
    let mut values = 0;
    for (n, rows, groups, pair) in [
        (1, 16, 1, false),
        (1, 80, 64, true),
        (2, 32, 2, true),
        (2, 64, 344, false),
        (3, 16, 7, true),
        (4, 272, 64, false),
        (7, 80, 3, true),
        (16, 16, 344, true),
    ] {
        let case = Case::new(n, rows, groups, pair)?;
        for &port in ports {
            case.run(port, 0)?;
            tests += 1;
            values += case.output.len();
        }
    }
    // Every lane gets a distinct block before competing for work. This
    // also checks AP capability and state handling before model upload.
    // Include the 64-row reservations, partial last blocks, the two
    // input tables, and the dynamic tail of the long dot products.
    let shapes: &[(usize, usize, usize, bool)] = if ports == Port::FFN {
        &[(2, 336, 64, true), (2, 336, 344, false)]
    } else {
        &[(7, 320, 64, true)]
    };
    for &(n, rows, groups, pair) in shapes {
        use super::{boot, pool::Pool, MpServices};
        let case = Case::new(n, rows, groups, pair)?;
        let total = rows * (1 + pair as usize);
        let joined = case.join()?;
        let h = boot::get_handle_for_protocol::<MpServices>().map_err(|_| "ERROR mp")?;
        let mp = boot::open_protocol_exclusive::<MpServices>(h).map_err(|_| "ERROR mp")?;
        let pool = Pool::start(&mp, 4)?;
        for &port in ports {
            let mut trial = Trial::new(port, false);
            trial.shadow = true;
            let job = case.job(if port.zmm() { &joined } else { &case.w }, Some(&trial));
            if !pool.run(&job) {
                return Err("ERROR vnni pool");
            }
            case.verify()?;
            if trial.checked.load(Ordering::Relaxed) != case.output.len()
                || trial.mismatches.load(Ordering::Relaxed) != 0
            {
                return Err("ERROR vnni shadow");
            }
            let counts = if n == 2 {
                [0, 1, 0, 0]
            } else if port.triples() {
                [0, 0, 1, 1]
            } else {
                [1, 1, 0, 1]
            };
            if trial.snapshot() != counts.map(|w| w * total / 8 * groups) {
                return Err("ERROR vnni count");
            }
            tests += 1;
            values += case.output.len();
        }
        let v = pool.vectors();
        if v.restored != v.entered
            || v.skipped != 0
            || v.rows != total * ports.len()
            || pool.stats().rows.iter().any(|&r| r < 64 * ports.len())
        {
            return Err("ERROR vnni state");
        }
    }
    if avx::status()? != original {
        return Err("ERROR vnni state");
    }
    Ok(format!("{tag} {tests} {values}"))
}

pub fn bench(args: &str) -> Check<String> {
    let mut fields = args.split(' ');
    let variant = fields.next().and_then(Port::parse).ok_or("ERROR micro")?;
    let n = match fields.next() {
        Some("1") => 1,
        Some("2") => 2,
        Some("3") if variant.triples() || variant == Port::ZwordPf => 3,
        Some("4") => 4,
        _ => return Err("ERROR micro"),
    };
    let (rows, reps) = match fields.next() {
        Some("hot") if variant.zmm() => (16, 32),
        Some("hot") => (8, 32),
        Some("mid") => (512, 2),
        Some("stream") => (16384, 1),
        _ => return Err("ERROR micro"),
    };
    if fields.next().is_some() {
        return Err("ERROR micro");
    }
    let case = Case::new(n, rows, 64, false)?;
    let (ticks, panels, restores) = case.run(variant, reps)?;
    if ticks == 0 {
        return Err("ERROR micro timer");
    }
    Ok(format!("MICRO {args} {ticks} {panels} {restores}"))
}

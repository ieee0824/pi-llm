//! Jobs borrow disjoint outputs and immutable inputs. A request owns
//! the AP pool. All three APs acknowledge even a two-lane comparison.
mod decode;
mod prompt;
mod tuning;
use super::Result;
use core::{
    cell::Cell,
    sync::atomic::{AtomicUsize, Ordering::Relaxed},
};
use decode::Decode;
#[cfg(target_arch = "x86_64")]
pub(super) use decode::Stride;
pub use prompt::InputPlan;
pub use tuning::Tuning;

#[derive(Clone, Copy, PartialEq, Debug)]
enum Plan {
    Base,
    Rows,
    Cached,
    Dense,
    Swap,
    Gdn,
    Kv,
    Quant,
    Experts,
    NoKv,
    NoGdn,
    Packed8,
    Packed16,
    Packed,
    PackedRows,
    Hc,
    Silu,
    Gates,
    Fast,
    PackedGates,
    PackedFast,
    Fast8,
    Fast16,
    FastRows,
    SeedFast,
    Seed8,
    SeedRows,
    Q8 { vector: bool, kernel: Q8Kernel },
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub(super) enum Q8Kernel {
    Single,
    Twin,
    Fetch,
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub(super) enum Joint {
    Separate,
    ShareInput,
    OneJob,
}

// These plans keep tvfast for all Q8_0 projections. Q8_K is a different
// activation format used only by the routed Q4_K experts.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub(super) struct ExpertPlan {
    pub vector: bool,
    pub group: bool,
    pub paired: bool,
}

impl ExpertPlan {
    fn parse(name: &str) -> Option<Self> {
        let (vector, group, paired) = match name {
            "k-tvfast" => (true, false, false),
            "g-tvfast" => (false, true, false),
            "p-tvfast" => (false, true, true),
            "kg-tvfast" => (true, true, false),
            "kp-tvfast" => (true, true, true),
            _ if Decode::parse(name).is_some() => (true, true, true),
            _ => return None,
        };
        Some(Self {
            vector,
            group,
            paired,
        })
    }
}

impl Plan {
    // Explicit prefixes apply to the six audited Q8 plans only. In
    // particular they cannot be nested or combined with seeded offsets.
    fn configuration(name: &str) -> Result<(Self, Joint)> {
        if ExpertPlan::parse(name).is_some() {
            return Ok((Self::parse("tvfast")?, Joint::Separate));
        }
        let (base, joint) = if let Some(s) = name.strip_prefix("r-") {
            (s, Joint::ShareInput)
        } else if let Some(s) = name.strip_prefix("j-") {
            (s, Joint::OneJob)
        } else {
            (name, Joint::Separate)
        };
        let plan = Self::parse(base)?;
        if joint != Joint::Separate && !matches!(plan, Self::PackedFast | Self::Q8 { .. }) {
            return Err("Q4 joint plan");
        }
        Ok((plan, joint))
    }

    fn panel8(self) -> bool {
        matches!(
            self,
            Self::Q8 { .. }
                | Self::SeedFast
                | Self::Seed8
                | Self::SeedRows
                | Self::Packed8
                | Self::Packed
                | Self::PackedRows
                | Self::PackedGates
                | Self::PackedFast
                | Self::Fast8
                | Self::FastRows
        )
    }
    fn panel16(self) -> bool {
        matches!(
            self,
            Self::Q8 { .. }
                | Self::SeedFast
                | Self::SeedRows
                | Self::Packed16
                | Self::Packed
                | Self::PackedRows
                | Self::PackedGates
                | Self::PackedFast
                | Self::Fast16
                | Self::FastRows
        )
    }
    fn parse(name: &str) -> Result<Self> {
        Ok(match name {
            "base" => Self::Base,
            "rows" => Self::Rows,
            "cached" => Self::Cached,
            "dense" => Self::Dense,
            "swap" => Self::Swap,
            "gdn" => Self::Gdn,
            "kv" => Self::Kv,
            "quant" => Self::Quant,
            "experts" => Self::Experts,
            "no-kv" => Self::NoKv,
            "no-gdn" => Self::NoGdn,
            "p8" => Self::Packed8,
            "p16" => Self::Packed16,
            "pall" => Self::Packed,
            "prows" => Self::PackedRows,
            "hc" => Self::Hc,
            "silu" => Self::Silu,
            "gates" => Self::Gates,
            "fast" => Self::Fast,
            "pgates" => Self::PackedGates,
            "pfast" => Self::PackedFast,
            "p8fast" => Self::Fast8,
            "p16fast" => Self::Fast16,
            "rfast" => Self::FastRows,
            "sfast" => Self::SeedFast,
            "s8fast" => Self::Seed8,
            "srfast" => Self::SeedRows,
            "vfast" => Self::Q8 {
                vector: true,
                kernel: Q8Kernel::Single,
            },
            "tfast" | "tvfast" => Self::Q8 {
                vector: name == "tvfast",
                kernel: Q8Kernel::Twin,
            },
            "ffast" | "fvfast" => Self::Q8 {
                vector: name == "fvfast",
                kernel: Q8Kernel::Fetch,
            },
            _ => return Err("Q4 plan"),
        })
    }
}

#[inline]
pub(super) fn ticks() -> u64 {
    #[cfg(all(target_arch = "x86_64", target_os = "uefi"))]
    // SAFETY: the UEFI x86_64 guest runs at CPL0 with SSE2.
    unsafe {
        crate::panel::timestamp()
    }
    #[cfg(not(all(target_arch = "x86_64", target_os = "uefi")))]
    {
        0
    }
}

#[repr(align(64))]
#[derive(Default)]
pub(super) struct Lane {
    wide: bool,
    #[cfg(target_os = "uefi")]
    cpu: Option<crate::panel::Q4Cpu>,
    #[cfg(target_os = "uefi")]
    cached: bool,
    work: AtomicUsize,
    entered: AtomicUsize,
    restored: AtomicUsize,
    decode: Decode,
    profile_guards: bool,
    peak: AtomicUsize,
}

impl Lane {
    pub(super) fn wide(&self) -> bool {
        self.wide
    }
    pub(super) fn guard(&self, run: impl FnOnce()) -> Result<()> {
        if !self.wide {
            return Err("Q4 unavailable wide state");
        }
        self.entered.fetch_add(1, Relaxed);
        let start = self.profile_guards.then(ticks);
        #[cfg(target_arch = "x86_64")]
        let ok = {
            #[cfg(target_os = "uefi")]
            if self.cached {
                let cpu = self.cpu.as_ref().ok_or("Q4 missing local state")?;
                // SAFETY: the pool pins each lane to the CPU that supplied
                // its capabilities. Guarded closures only do arithmetic.
                unsafe { cpu.guard(run) }
            } else {
                crate::panel::with_wide_state(run)
            }
            #[cfg(not(target_os = "uefi"))]
            {
                crate::panel::with_wide_state(run)
            }
        };
        #[cfg(not(target_arch = "x86_64"))]
        let ok = {
            let _ = run;
            false
        };
        if !ok {
            return Err("Q4 worker state");
        }
        if let Some(t) = start {
            self.peak
                .fetch_max(ticks().wrapping_sub(t) as usize, Relaxed);
        }
        self.restored.fetch_add(1, Relaxed);
        Ok(())
    }
}

pub struct Run {
    plan: Plan,
    joint: Joint,
    width: usize,
    lanes: [Lane; 4],
    #[cfg(target_os = "uefi")]
    pool: Option<crate::panel::Q4Pool>,
    dispatched: Cell<usize>,
    profile: [Cell<u64>; 7],
    total: Cell<u64>,
    q8prep: Cell<u64>,
    qsa: u8,
    qsa_profile: [Cell<u64>; 2],
    tuning: Tuning,
    pub(super) prompt: InputPlan,
    input_counts: Cell<[usize; 3]>,
    opt_profile: [Cell<u64>; 8],
    dot_profile: [Cell<u64>; 3],
    inputs: Cell<usize>,
    bundles: Cell<usize>,
    shared: Cell<usize>,
    pub(super) expert_plan: ExpertPlan,
    expert_counts: Cell<[usize; 3]>,
    mixer_counts: Cell<[usize; 4]>,
    stream_counts: Cell<[usize; 4]>,
}

#[derive(Clone, Debug, Default)]
pub struct Stats {
    pub jobs: usize,
    pub work: [usize; 4],
    pub entered: [usize; 4],
    pub restored: [usize; 4],
    /// Q4, Q8, BF16, F32, grouped experts, GDN, full attention.
    pub ticks: [u64; 7],
    pub total: u64,
}

impl Run {
    pub fn valid(name: &str, width: usize) -> bool {
        matches!(width, 1 | 2 | 4)
            && Plan::configuration(name).is_ok_and(|(plan, joint)| {
                (plan != Plan::Base || width == 1)
                    && (width == 4 || (joint == Joint::Separate && !Self::expert_name(name)))
            })
    }

    pub fn new(name: &str, width: usize, wide: bool) -> Result<Self> {
        if !Self::valid(name, width) || (wide && !super::wide_available()) {
            return Err("Q4 worker configuration");
        }
        let (plan, joint) = Plan::configuration(name)?;
        if joint != Joint::Separate && !wide {
            return Err("Q4 joint CPU");
        }
        if Self::expert_name(name) && (!wide || !Self::decode_supported(name)) {
            return Err("Q4 expert CPU");
        }
        #[cfg(target_os = "uefi")]
        let pool = if width > 1 {
            Some(crate::panel::Q4Pool::start(width)?)
        } else {
            None
        };
        let mut lanes: [Lane; 4] = core::array::from_fn(|_| Lane::default());
        for l in &mut lanes[..width] {
            l.wide = wide;
            l.decode = Decode::parse(name).unwrap_or_default();
        }
        #[cfg(target_os = "uefi")]
        {
            let init = |l: &mut Lane| {
                if l.decode.zmm && !decode::bw() {
                    return;
                }
                l.cpu = crate::panel::Q4Cpu::capture(l.wide);
                l.cached = !matches!(plan, Plan::Base | Plan::Rows);
            };
            if let Some(team) = &pool {
                if !team.run(lanes.each_mut().map(|l| move || init(l))) {
                    return Err("Q4 worker start");
                }
            } else {
                init(&mut lanes[0]);
            }
            // Even parked siblings must restore their entry state.
            let initialized = if pool.is_some() { lanes.len() } else { 1 };
            if lanes[..initialized].iter().any(|l| l.cpu.is_none()) {
                return Err("Q4 worker features");
            }
        }
        Ok(Self {
            plan,
            joint,
            width,
            lanes,
            #[cfg(target_os = "uefi")]
            pool,
            dispatched: Cell::new(0),
            profile: Default::default(),
            total: Cell::new(0),
            q8prep: Cell::new(0),
            qsa: Self::QSA_DEFAULT,
            qsa_profile: Default::default(),
            tuning: Tuning::default(),
            prompt: InputPlan::default(),
            input_counts: Cell::new([0; 3]),
            opt_profile: Default::default(),
            dot_profile: Default::default(),
            inputs: Cell::new(0),
            bundles: Cell::new(0),
            shared: Cell::new(0),
            expert_plan: ExpertPlan::parse(name).unwrap_or_default(),
            expert_counts: Cell::new([0; 3]),
            mixer_counts: Cell::new([0; 4]),
            stream_counts: Cell::new([0; 4]),
        })
    }
    pub fn ids(&self) -> [u32; 4] {
        #[cfg(target_os = "uefi")]
        if let Some(t) = &self.pool {
            return t.ids();
        }
        [u32::MAX; 4]
    }
    pub(super) fn supports_prefill(&self) -> bool {
        self.width == 4
            && self.lanes[0].wide
            && matches!(
                self.plan,
                Plan::PackedFast | Plan::SeedFast | Plan::Q8 { .. }
            )
    }
    pub fn q8_name(name: &str) -> bool {
        matches!(
            Plan::configuration(name),
            Ok((Plan::PackedFast | Plan::Q8 { .. }, _))
        )
    }
    pub(super) fn joint(&self) -> Joint {
        self.joint
    }
    pub(super) fn record_joint(&self, n: usize) {
        self.bundles.set(self.bundles.get() + 1);
        self.shared.set(self.shared.get() + n - 1);
    }
    pub fn expert_name(name: &str) -> bool {
        ExpertPlan::parse(name).is_some()
    }
    pub(super) fn record_experts(&self, positions: usize, pairs: usize) {
        let [jobs, n, p] = self.expert_counts.get();
        self.expert_counts.set([jobs + 1, n + positions, p + pairs]);
    }
    pub fn expert_counts(&self) -> [usize; 3] {
        self.expert_counts.get()
    }
    pub(super) fn record_mixer(&self, q8: bool, n: usize) {
        let mut counts = self.mixer_counts.get();
        let k = if q8 { 0 } else { 2 };
        counts[k] += 1;
        counts[k + 1] += n;
        self.mixer_counts.set(counts);
    }
    pub fn mixer_counts(&self) -> [usize; 4] {
        self.mixer_counts.get()
    }
    pub fn joint_counts(&self) -> [usize; 3] {
        [self.inputs.get(), self.bundles.get(), self.shared.get()]
    }
    #[cfg(target_arch = "x86_64")]
    pub(super) fn vector_input(&self) -> bool {
        self.fast_dense() && matches!(self.plan, Plan::Q8 { vector: true, .. })
    }
    #[cfg(target_arch = "x86_64")]
    pub(super) fn q8_kernel(&self) -> Q8Kernel {
        match self.plan {
            Plan::Q8 { kernel, .. } => kernel,
            _ => Q8Kernel::Single,
        }
    }
    pub(super) fn base(&self) -> bool {
        self.plan == Plan::Base
    }
    pub(super) fn simd(&self) -> bool {
        self.lanes[0].wide && self.plan != Plan::Swap
    }
    pub(super) fn fast_dense(&self) -> bool {
        self.lanes[0].wide && !matches!(self.plan, Plan::Base | Plan::Rows | Plan::Cached)
    }
    pub(super) fn local(&self) -> &Lane {
        &self.lanes[0]
    }
    pub(super) fn seeded(&self) -> bool {
        matches!(self.plan, Plan::SeedFast | Plan::Seed8 | Plan::SeedRows)
    }
    pub(super) fn vector_gate(&self) -> bool {
        self.seeded()
            || matches!(
                self.plan,
                Plan::Q8 { .. }
                    | Plan::Fast
                    | Plan::PackedFast
                    | Plan::Fast8
                    | Plan::Fast16
                    | Plan::FastRows
            )
    }
    pub(super) fn silu(&self) -> bool {
        self.vector_gate() || matches!(self.plan, Plan::Silu | Plan::Gates | Plan::PackedGates)
    }
    pub(super) fn gates(&self) -> bool {
        self.vector_gate() || matches!(self.plan, Plan::Hc | Plan::Gates | Plan::PackedGates)
    }
    pub(super) fn panel8(&self) -> bool {
        self.plan.panel8()
    }
    pub(super) fn panel16(&self) -> bool {
        self.plan.panel16()
    }
    pub fn packed_name(name: &str) -> bool {
        Plan::configuration(name).is_ok_and(|(p, _)| p.panel8() || p.panel16())
    }
    pub(super) fn gdn(&self) -> bool {
        self.silu()
            || self.gates()
            || self.panel8()
            || self.panel16()
            || matches!(
                self.plan,
                Plan::Swap | Plan::Gdn | Plan::Kv | Plan::Quant | Plan::Experts | Plan::NoKv
            )
    }
    pub(super) fn kv(&self) -> bool {
        self.silu()
            || self.gates()
            || self.panel8()
            || self.panel16()
            || matches!(
                self.plan,
                Plan::Kv | Plan::Quant | Plan::Experts | Plan::NoGdn
            )
    }
    pub(super) fn fast_quant(&self) -> bool {
        self.silu()
            || self.gates()
            || self.panel8()
            || self.panel16()
            || matches!(
                self.plan,
                Plan::Quant | Plan::Experts | Plan::NoKv | Plan::NoGdn
            )
    }
    pub(super) fn experts(&self) -> bool {
        self.fast_quant()
            && !matches!(
                self.plan,
                Plan::Quant | Plan::PackedRows | Plan::FastRows | Plan::SeedRows
            )
    }
    pub(super) fn record_gdn(&self, start: u64) {
        self.record(5, start)
    }
    pub(super) fn record_kv(&self, start: u64) {
        self.record(6, start)
    }
    pub(super) fn record(&self, i: usize, start: u64) {
        let t = &self.profile[i];
        t.set(t.get().wrapping_add(ticks().wrapping_sub(start)));
    }
    pub(super) fn record_total(&self, start: u64) {
        self.total
            .set(self.total.get().wrapping_add(ticks().wrapping_sub(start)));
    }
    pub(super) fn record_prepare(&self, start: u64) {
        self.inputs.set(self.inputs.get() + 1);
        self.q8prep
            .set(self.q8prep.get().wrapping_add(ticks().wrapping_sub(start)));
    }
    pub const QSA_DEFAULT: u8 = 7;
    // Independent controls for index scoring, selected keys and masked exp.
    pub fn set_qsa(&mut self, flags: u8) -> Result<()> {
        if flags > 7 {
            return Err("Q4 qsa");
        }
        self.qsa = flags;
        Ok(())
    }
    pub(super) fn qsa(&self) -> u8 {
        // Keep the single-thread reference and non-tiled plans independent.
        if self.kv() {
            self.qsa
        } else {
            0
        }
    }
    // BSP wall clock around each phase, including dispatch and join.
    pub(super) fn record_qsa(&self, kind: usize, start: u64) {
        let total = &self.qsa_profile[kind];
        total.set(total.get().wrapping_add(ticks().wrapping_sub(start)));
    }
    pub fn qsa_cost(&self) -> [u64; 2] {
        self.qsa_profile.each_ref().map(Cell::get)
    }
    /// Inclusive model, Q8 projection and activation ticks at the same boundary.
    pub fn q8_cost(&self) -> [u64; 3] {
        [self.total.get(), self.profile[1].get(), self.q8prep.get()]
    }
    pub fn stats(&self) -> Stats {
        Stats {
            jobs: self.dispatched.get(),
            work: self.lanes.each_ref().map(|l| l.work.load(Relaxed)),
            entered: self.lanes.each_ref().map(|l| l.entered.load(Relaxed)),
            restored: self.lanes.each_ref().map(|l| l.restored.load(Relaxed)),
            ticks: self.profile.each_ref().map(|t| t.get()),
            total: self.total.get(),
        }
    }
    #[cfg(target_os = "uefi")]
    fn finish_cpus(&self) -> Result<()> {
        let mut ok = [false; 4];
        if let Some(pool) = &self.pool {
            let mut results = ok.iter_mut();
            let jobs = self.lanes.each_ref().map(|l| {
                let slot = results.next().unwrap();
                move || *slot = l.cpu.as_ref().is_some_and(|cpu| cpu.finish())
            });
            if !pool.run(jobs) || !ok.iter().all(|&v| v) {
                return Err("Q4 processor restore");
            }
        } else if !self.lanes[0].cpu.as_ref().is_some_and(|cpu| cpu.finish()) {
            return Err("Q4 BSP restore");
        }
        Ok(())
    }
    pub fn validate(&self) -> Result<()> {
        #[cfg(target_os = "uefi")]
        self.finish_cpus()?;
        let s = self.stats();
        if s.entered != s.restored
            || s.work[self.width..].iter().any(|&n| n != 0)
            || s.entered[self.width..].iter().any(|&n| n != 0)
        {
            return Err("Q4 lane accounting");
        }
        Ok(())
    }

    pub(super) fn split<T: Send>(
        &self,
        a: &mut [T],
        stride: usize,
        f: impl Fn(&Lane, usize, &mut [T]) -> Result<()> + Sync,
    ) -> Result<()> {
        self.split2(a, stride, &mut [] as &mut [u8], 0, |l, start, x, _| {
            f(l, start, x)
        })
    }

    pub(super) fn split2<T: Send, U: Send>(
        &self,
        a: &mut [T],
        sa: usize,
        b: &mut [U],
        sb: usize,
        f: impl Fn(&Lane, usize, &mut [T], &mut [U]) -> Result<()> + Sync,
    ) -> Result<()> {
        if sa == 0 || a.is_empty() || a.len() % sa != 0 {
            return Err("Q4 job bounds");
        }
        let n = a.len() / sa;
        if n.checked_mul(sb) != Some(b.len()) {
            return Err("Q4 job shape");
        }
        let width = if n < self.width { 1 } else { self.width };
        if width == 1 {
            f(&self.lanes[0], 0, a, b)?;
            self.lanes[0].work.fetch_add(n, Relaxed);
            return Ok(());
        }
        // Count units (rows, heads, experts). Split both slices before
        // publishing. An AP never has access to any other lane's output.
        let mut first = 0;
        let mut a = a;
        let mut b = b;
        let mut result = [Err("Q4 unclaimed task"); 4];
        let mut slots = result.iter_mut();
        let f = &f;
        let jobs = core::array::from_fn::<_, 4, _>(|i| {
            let count = if i < width {
                n / width + usize::from(i < n % width)
            } else {
                0
            };
            let start = first;
            first += count;
            let (x, tail) = core::mem::take(&mut a).split_at_mut(count * sa);
            a = tail;
            let (y, tail) = core::mem::take(&mut b).split_at_mut(count * sb);
            b = tail;
            let lane = &self.lanes[i];
            let slot = slots.next().unwrap();
            move || {
                *slot = if count == 0 {
                    Ok(())
                } else {
                    let r = f(lane, start, x, y);
                    if r.is_ok() {
                        lane.work.fetch_add(count, Relaxed);
                    }
                    r
                };
            }
        });
        self.dispatched.set(self.dispatched.get() + 1);
        #[cfg(target_os = "uefi")]
        if !self.pool.as_ref().ok_or("Q4 no pool")?.run(jobs) {
            return Err("Q4 job join");
        }
        #[cfg(not(target_os = "uefi"))]
        for mut execute in jobs {
            execute();
        }
        for item in result {
            item?;
        }
        Ok(())
    }
}

#[cfg(target_os = "uefi")]
impl Drop for Run {
    fn drop(&mut self) {
        // The owner also validates explicitly before publishing success.
        // Errors or a cable disconnect can skip that point. The pool is
        // still alive here and its final STOP joins every AP afterwards.
        let _ = self.finish_cpus();
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn qsa_controls() {
        assert_eq!(Run::new("base", 1, false).unwrap().qsa(), 0);
        let mut r = Run::new("fast", 4, false).unwrap();
        assert_eq!(r.qsa(), Run::QSA_DEFAULT);
        for flags in 0..8 {
            r.set_qsa(flags).unwrap();
            assert_eq!(r.qsa(), flags);
        }
        assert!(r.set_qsa(8).is_err());
        assert_eq!(r.qsa(), 7);
        assert_eq!(r.qsa_cost(), [0, 0]);
    }
    #[test]
    fn whole_units_bounds_and_join_on_failure() {
        for count in [1, 2, 4] {
            let run = Run::new("rows", count, false).unwrap();
            for n in 1..=65 {
                let mut a = alloc::vec![0usize;n*3];
                let mut b = alloc::vec![0i32;n*8];
                run.split2(&mut a, 3, &mut b, 8, |_, start, a, b| {
                    for (k, x) in a.iter_mut().enumerate() {
                        *x = start * 3 + k;
                    }
                    for (k, x) in b.iter_mut().enumerate() {
                        *x = (start * 8 + k) as i32;
                    }
                    Ok(())
                })
                .unwrap();
                assert!(a.iter().copied().eq(0..n * 3));
                assert!(b.iter().copied().eq(0..(n * 8) as i32));
            }
            assert!(run.split(&mut [0; 2], 0, |_, _, _| Ok(())).is_err());
            assert!(run.split(&mut [0; 5], 2, |_, _, _| Ok(())).is_err());
            assert!(run
                .split2(&mut [0; 2], 1, &mut [0; 3], 1, |_, _, _, _| Ok(()))
                .is_err());
            let mut a = [0u32; 12];
            assert_eq!(
                run.split(&mut a, 1, |_, start, a| {
                    a.fill(1);
                    if start == 0 {
                        Err("lane")
                    } else {
                        Ok(())
                    }
                }),
                Err("lane")
            );
            assert_eq!(a, [1; 12]);
            run.validate().unwrap();
        }
        for (m, c) in [
            ("base", 2),
            ("base", 4),
            ("other", 1),
            ("rows", 3),
            ("kv", 5),
            ("experts", 0),
        ] {
            assert!(Run::new(m, c, false).is_err());
        }
    }
}

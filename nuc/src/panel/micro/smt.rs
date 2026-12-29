//! Match two APs on the non-BSP core against APs on different cores.
//! The BSP waits in one synchronous MP Services call for every test.
use super::{avx, reserve, Case, Check, Port};
use crate::panel::{boot, MpServices};
use alloc::{format, string::String, vec::Vec};
use core::{
    arch::x86_64::__cpuid,
    ffi::c_void,
    fmt::Write,
    hint::spin_loop,
    sync::atomic::{AtomicBool, AtomicU64, AtomicUsize, Ordering::*},
    time::Duration,
};

#[derive(Clone, Copy, Default)]
struct Cpu {
    apic: u32,
    core: u32,
    thread: u32,
}

pub(in crate::panel) fn local_id() -> u32 {
    __cpuid(1).ebx >> 24
}

// Only the BSP consults MP Services, before the persistent APs are started.
pub(in crate::panel) fn pool_ids(mp: &MpServices) -> Option<[u32; 4]> {
    identify(mp).ok().map(|cpus| cpus.map(|cpu| cpu.apic))
}

const BAD: &str = "ERROR topology";

// Output order is fixed by the physical topology, not EFI's handle order.
// BSP, two siblings on the other core, then the BSP's own sibling.
fn identify(mp: &MpServices) -> Check<[Cpu; 4]> {
    let count = mp.get_number_of_processors().map_err(|_| BAD)?;
    if count.total != 4 || count.enabled != 4 {
        return Err(BAD);
    }
    let bsp = mp.who_am_i().map_err(|_| BAD)?;
    let mut cpus = [Cpu::default(); 4];
    let mut package = None;
    for (i, cpu) in cpus.iter_mut().enumerate() {
        let info = mp.get_processor_info(i).map_err(|_| BAD)?;
        let loc = &info.location;
        if !info.is_enabled()
            || !info.is_healthy()
            || (i == bsp) != info.is_bsp()
            || info.processor_id > 255
            || package.is_some_and(|p| p != loc.package)
        {
            return Err(BAD);
        }
        package = Some(loc.package);
        *cpu = Cpu {
            apic: info.processor_id as u32,
            core: loc.core,
            thread: loc.thread,
        };
    }
    if bsp >= 4 || cpus[bsp].apic != local_id() {
        return Err(BAD);
    }
    cpus.swap(0, bsp);
    let a = cpus[0];
    cpus[1..].sort_unstable_by_key(|c| (c.core == a.core, c.core, c.thread));
    let [_, b, c, d] = cpus;
    if a.core != d.core
        || b.core != c.core
        || a.core == b.core
        || a.thread == d.thread
        || b.thread == c.thread
        || cpus
            .iter()
            .enumerate()
            .any(|(i, cpu)| cpus[..i].iter().any(|p| p.apic == cpu.apic))
    {
        return Err(BAD);
    }
    Ok(cpus)
}

pub fn topology() -> Check<String> {
    let handle = boot::get_handle_for_protocol::<MpServices>().map_err(|_| BAD)?;
    let mp = boot::open_protocol_exclusive::<MpServices>(handle).map_err(|_| BAD)?;
    let mut s = String::from("TOPO");
    for c in identify(&mp)? {
        write!(s, " {}:{}:{}", c.apic, c.core, c.thread).unwrap();
    }
    Ok(s)
}

#[repr(align(64))]
struct Lane {
    cpu: Cpu,
    case: Case,
    claimed: AtomicBool,
    start: AtomicU64,
    end: AtomicU64,
    ticks: AtomicU64,
}

struct Work {
    lanes: Vec<Lane>,
    port: Option<Port>,
    reps: usize,
    ready: AtomicUsize,
    active: AtomicUsize,
    peak: AtomicUsize,
    done: AtomicUsize,
}

pub(super) struct SyncPoint<'a> {
    work: &'a Work,
    lane: &'a Lane,
}

impl SyncPoint<'_> {
    pub(super) fn begin(&self) -> Check<()> {
        let w = self.work;
        w.ready.fetch_add(1, AcqRel);
        // Bounded rendezvous *outside* the AVX state guard. A missing AP
        // invalidates the entire sample, including the other APs' times.
        for _ in 0..1_000_000 {
            if w.ready.load(Acquire) == w.lanes.len() {
                let active = w.active.fetch_add(1, AcqRel) + 1;
                w.peak.fetch_max(active, Relaxed);
                // SAFETY: the target is x64 with SSE2 and TSC.
                self.lane.start.store(unsafe { avx::timestamp() }, Relaxed);
                return Ok(());
            }
            spin_loop();
        }
        Err("ERROR rendezvous")
    }

    pub(super) fn end(&self) {
        // SAFETY: this AP has finished the same guarded work.
        self.lane.end.store(unsafe { avx::timestamp() }, Relaxed);
        self.work.active.fetch_sub(1, AcqRel);
    }
}

// All fixed sizes are multiples of 64. Four independent sums consume
// every byte. black_box prevents hoisting the repeated hot-cache pass.
#[inline(never)]
fn read_all(bytes: &[u8]) -> [u64; 2] {
    use core::arch::x86_64::*;
    // SAFETY: SSE2 is baseline on x64; unaligned 16-byte reads in one line.
    unsafe {
        let mut sums = [_mm_setzero_si128(); 4];
        for line in bytes.chunks_exact(64) {
            for (i, dst) in sums.iter_mut().enumerate() {
                *dst = _mm_add_epi64(*dst, _mm_loadu_si128(line.as_ptr().add(i * 16).cast()));
            }
        }
        let mut result = [0u64; 2];
        _mm_storeu_si128(
            result.as_mut_ptr().cast(),
            _mm_add_epi64(
                _mm_add_epi64(sums[0], sums[1]),
                _mm_add_epi64(sums[2], sums[3]),
            ),
        );
        result
    }
}

pub fn clock() -> String {
    let mut s = String::from("CLOCK");
    for _ in 0..5 {
        // SAFETY: this runs on the BSP, outside the AVX guard.
        let begin = unsafe { avx::timestamp() };
        boot::stall(Duration::from_millis(20));
        let ticks = unsafe { avx::timestamp() }.wrapping_sub(begin);
        write!(s, " {ticks}").unwrap();
    }
    s
}

extern "efiapi" fn run(arg: *mut c_void) {
    // SAFETY: the only caller holds Work and all its buffers through the
    // blocking MP call. Each participating AP owns its own case and clocks.
    let work = unsafe { &*arg.cast::<Work>() };
    let id = local_id();
    let Some(lane) = work.lanes.iter().find(|l| l.cpu.apic == id) else {
        return;
    };
    if lane.claimed.swap(true, AcqRel) {
        return;
    }
    let sync = SyncPoint { work, lane };
    let Some(port) = work.port else {
        let w = &lane.case.w;
        let expected = read_all(w);
        if sync.begin().is_err() {
            return;
        }
        // SAFETY: ordered TSC reads on the same x64 AP.
        let t = unsafe { avx::timestamp() };
        let mut same = true;
        for _ in 0..work.reps {
            same &= read_all(core::hint::black_box(w)) == expected;
        }
        let ticks = unsafe { avx::timestamp() }.wrapping_sub(t);
        sync.end();
        if same {
            lane.ticks.store(ticks, Relaxed);
            work.done.fetch_add(1, AcqRel);
        }
        return;
    };
    if let Ok((ticks, panels, restores)) =
        lane.case
            .execute(port, work.reps, &lane.case.w, Some(&sync))
    {
        if panels == lane.case.rows * 8 * work.reps
            && restores == lane.case.rows.div_ceil(256) * (work.reps + 1)
        {
            lane.ticks.store(ticks, Relaxed);
            work.done.fetch_add(1, AcqRel);
        }
    }
}

pub fn contend(args: &str) -> Check<String> {
    const FAIL: &str = "ERROR contend";
    let mut fields = args.split(' ');
    let port = match fields.next() {
        Some("read") => None,
        Some(name) => Some(
            Port::parse(name)
                .filter(|p| *p != Port::Expanded && !p.vnni())
                .ok_or(FAIL)?,
        ),
        None => return Err(FAIL),
    };
    let (rows, reps) = match fields.next() {
        Some("hot") => (8, 256),
        Some("stream") => (16384, 1),
        _ => return Err(FAIL),
    };
    let subset: &[usize] = match fields.next() {
        Some("solo") => &[1],
        Some("same") => &[1, 2],
        Some("apart") => &[1, 3],
        Some("all") => &[1, 2, 3],
        _ => return Err(FAIL),
    };
    if fields.next().is_some() {
        return Err(FAIL);
    }
    let handle = boot::get_handle_for_protocol::<MpServices>().map_err(|_| BAD)?;
    let mp = boot::open_protocol_exclusive::<MpServices>(handle).map_err(|_| BAD)?;
    let cpus = identify(&mp)?;
    let mut lanes = reserve(subset.len())?;
    for &i in subset {
        lanes.push(Lane {
            cpu: cpus[i],
            case: Case::new(1, rows, 64, false)?,
            claimed: false.into(),
            start: 0.into(),
            end: 0.into(),
            ticks: 0.into(),
        });
    }
    let work = Work {
        lanes,
        port,
        reps,
        ready: 0.into(),
        active: 0.into(),
        peak: 0.into(),
        done: 0.into(),
    };
    let arg = core::ptr::from_ref(&work).cast_mut().cast();
    mp.startup_all_aps(false, run, arg, None, Some(Duration::from_secs(30)))
        .map_err(|_| FAIL)?;
    if work.done.load(Acquire) != subset.len()
        || work.peak.load(Relaxed) != subset.len()
        || work.active.load(Relaxed) != 0
    {
        return Err(FAIL);
    }
    let mut output = format!("CONTEND {args} {}", rows * 8 * reps);
    let (mut last, mut first) = (0, u64::MAX);
    for l in &work.lanes {
        let start = l.start.load(Relaxed);
        let end = l.end.load(Relaxed);
        let ticks = l.ticks.load(Relaxed);
        if start >= end || ticks == 0 || ticks > end - start {
            return Err(FAIL);
        }
        last = last.max(start);
        first = first.min(end);
        write!(output, " {}:{ticks}:{start}:{end}", l.cpu.apic).unwrap();
    }
    if last >= first {
        return Err("ERROR contend overlap");
    }
    Ok(output)
}

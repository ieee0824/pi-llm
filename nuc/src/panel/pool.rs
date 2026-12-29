//! One producer (BSP) and exactly three APs for the lifetime of one request.
//! No firmware, allocator, or output protocol access from an AP.
use super::{avx, Job, PoolStats, VectorStats, Vectors};
use core::{
    ffi::c_void,
    hint::spin_loop,
    ptr,
    sync::atomic::{AtomicPtr, AtomicUsize, Ordering::*},
};

const APS: usize = 3;
const BSP: usize = APS;
const STOP: usize = usize::MAX;
const IDLE: usize = 1;

#[cfg(any(test, target_os = "uefi"))]
mod pair;
#[cfg(all(feature = "qwen4", any(test, target_os = "uefi")))]
mod q4;
#[cfg(all(feature = "qwen4", target_os = "uefi"))]
pub(crate) use firmware::Q4Pool;

#[repr(align(64))]
#[derive(Default)]
struct Lane(Vectors);

struct Shared {
    width: usize,
    arrived: AtomicUsize,
    generation: AtomicUsize,
    job: AtomicPtr<c_void>,
    #[cfg(all(feature = "native-generate", target_os = "uefi"))]
    ap_offset: AtomicUsize,
    done: AtomicUsize,
    active: AtomicUsize,
    overlap: AtomicUsize,
    lanes: [Lane; 4],
    #[cfg(any(test, target_os = "uefi"))]
    routing: pair::Routing,
}

impl Shared {
    fn new(width: usize) -> Self {
        assert!(width == APS || width == APS + 1);
        Self {
            width,
            arrived: 0.into(),
            generation: 0.into(),
            job: AtomicPtr::new(ptr::null_mut()),
            #[cfg(all(feature = "native-generate", target_os = "uefi"))]
            ap_offset: 0.into(),
            done: 0.into(),
            active: 0.into(),
            overlap: 0.into(),
            lanes: Default::default(),
            #[cfg(any(test, target_os = "uefi"))]
            routing: Default::default(),
        }
    }

    fn serve(&self) {
        #[cfg(target_os = "uefi")]
        let id = if self.routing.expected.is_some() {
            crate::panel::micro::smt::local_id()
        } else {
            u32::MAX
        };
        #[cfg(not(target_os = "uefi"))]
        let id = u32::MAX;
        self.serve_as(id);
    }

    fn serve_as(&self, _id: u32) {
        let local = avx::Local::default();
        self.serve_with(_id, |lane| {
            // The generation publishes both the job type and the pointer.
            #[cfg(any(test, target_os = "uefi"))]
            if self.serve_pair(_id) {
                return;
            }
            // SAFETY: the remaining generations always carry a Job. Its
            // borrow lasts until all three readers have released done.
            let job = unsafe { &*self.job.load(Relaxed).cast::<Job<'_>>() };
            self.compute(lane, job, &local);
        });
    }

    // Select the AP loop once at startup. The panel and Qwen4 workers
    // have distinct, statically dispatched interpretations of the job.
    fn serve_with(&self, _id: u32, run: impl Fn(usize)) {
        #[cfg(any(test, target_os = "uefi"))]
        self.routing.register(_id);
        let lane = self.arrived.fetch_add(1, AcqRel);
        // A firmware that silently blocks instead of returning to the BSP
        // must not strand an AP in the initial rendezvous. Only a not-yet-
        // armed pool can be cancelled here, never a published job.
        for _ in 0..1_000_000 {
            if self.generation.load(Acquire) != 0 {
                break;
            }
            spin_loop();
        }
        let _ = self.generation.compare_exchange(0, STOP, AcqRel, Acquire);
        let mut last = IDLE;
        loop {
            let next = self.generation.load(Acquire);
            if next == STOP {
                return;
            }
            if next == last {
                spin_loop();
                continue;
            }
            last = next;
            // Each AP acknowledges once, including the two idle in a pair.
            run(lane);
            self.done.fetch_add(1, AcqRel);
        }
    }

    fn compute(&self, lane: usize, job: &Job<'_>, local: &avx::Local) {
        let v = &self.lanes[lane].0;
        // Count intersecting worker intervals, not CPU count or events
        // delivered. No barrier forces the intervals to overlap.
        if self.active.fetch_add(1, AcqRel) + 1 == self.width {
            self.overlap.fetch_add(1, Relaxed);
        }
        #[cfg(all(feature = "native-generate", target_os = "uefi"))]
        let offset = self.ap_offset.load(Relaxed);
        #[cfg(not(all(feature = "native-generate", target_os = "uefi")))]
        let offset = 0;
        let mut first = Some(offset + lane * 64);
        let limit = if lane == BSP { 256 } else { usize::MAX };
        let end = if job.second.is_some() {
            job.rows.next_multiple_of(64) + job.rows
        } else {
            job.rows
        };
        loop {
            if v.broken.load(Acquire) || !avx::part_local(job, v, first.take(), limit, local) {
                v.skipped.fetch_add(1, Relaxed);
                break;
            }
            // Restore IF and the complete vector context on the BSP at
            // least every 256 rows, even for the 151936-row output head.
            if lane != BSP || job.next.load(Relaxed) >= end {
                break;
            }
        }
        self.active.fetch_sub(1, AcqRel);
    }

    // Serialized by the owning BSP. Never abandon a borrowed job on a timeout.
    fn dispatch(&self, job: &Job<'_>, bsp: &avx::Local) -> bool {
        // A BSP callback must never overwrite its own outstanding borrow.
        if !self.job.load(Relaxed).is_null() {
            return false;
        }
        // Each lane gets one distinct 64-row unit before competing for
        // the rest. The output tail and padding are handled by chunk_at.
        self.publish(job, 64 * self.width);
        if self.width == APS + 1 {
            self.compute(BSP, job, bsp);
        }
        self.join() && job.complete()
    }

    fn publish(&self, job: &Job<'_>, first_unclaimed: usize) {
        job.next.store(first_unclaimed, Relaxed);
        self.done.store(0, Relaxed);
        self.job
            .store(ptr::from_ref(job).cast_mut().cast(), Relaxed);
        self.generation.fetch_add(1, Release);
    }

    fn join(&self) -> bool {
        self.wait_for_aps();
        self.job.store(ptr::null_mut(), Relaxed);
        self.lanes
            .iter()
            .all(|lane| !lane.0.broken.load(Relaxed) && lane.0.skipped.load(Relaxed) == 0)
    }

    fn wait_for_aps(&self) {
        while self.done.load(Acquire) != APS {
            spin_loop();
        }
    }

    fn stats(&self) -> PoolStats {
        PoolStats {
            width: self.width,
            rows: core::array::from_fn(|i| self.lanes[i].0.rows.load(Relaxed)),
            bsp_calls: self.lanes[BSP].0.entered.load(Relaxed),
            overlap: self.overlap.load(Relaxed),
        }
    }

    fn vectors(&self) -> VectorStats {
        let mut total = VectorStats::default();
        for lane in &self.lanes {
            let v = lane.0.snapshot();
            total.entered += v.entered;
            total.changed += v.changed;
            total.restored += v.restored;
            total.skipped += v.skipped;
            total.rows += v.rows;
        }
        total
    }
}

#[cfg(target_os = "uefi")]
mod firmware {
    use super::*;
    use crate::panel::{boot, Input, MatrixJob, MpServices};
    use alloc::sync::Arc;
    use core::{sync::atomic::AtomicU32, time::Duration};
    use uefi::{proto::pi::mp::Procedure, Event, Status};

    pub(crate) struct Pool {
        shared: Arc<Shared>,
        event: Option<Event>,
        bsp: avx::Local,
    }

    extern "efiapi" fn worker(arg: *mut c_void) {
        // SAFETY: Pool retains this allocation until the completion event,
        // including early returns from tokenization, network or inference.
        unsafe { &*arg.cast::<Shared>() }.serve();
    }

    impl Pool {
        pub(crate) fn start(mp: &MpServices, width: usize) -> Result<Self, &'static str> {
            if mp
                .get_number_of_processors()
                .map_err(|_| "ERROR mp")?
                .enabled
                != APS + 1
            {
                return Err("ERROR pool cpus");
            }
            if width == APS + 1 {
                let s = avx::status()?;
                if s[0] != 0 && s[6] == 0 {
                    return Err("ERROR pool bsp");
                }
            }
            let mut shared = Shared::new(width);
            if width == APS + 1 {
                shared.routing.expected = crate::panel::micro::smt::pool_ids(mp);
            }
            Self::launch(mp, shared, worker)
        }

        fn launch(
            mp: &MpServices,
            shared: Shared,
            worker: Procedure,
        ) -> Result<Self, &'static str> {
            let shared = Arc::new(shared);
            // SAFETY: no notification function or context, used at APPLICATION.
            let event = unsafe {
                boot::create_event(boot::EventType::empty(), boot::Tpl::APPLICATION, None, None)
            }
            .map_err(|_| "ERROR pool event")?;
            // SAFETY: the alias passed to MP Services expires before close_event.
            let handle = unsafe { event.unsafe_clone() };
            let arg = Arc::as_ptr(&shared).cast_mut().cast();
            if let Err(e) = mp.startup_all_aps(false, worker, arg, Some(handle), None) {
                let _ = boot::close_event(event);
                return Err(if e.status() == Status::UNSUPPORTED {
                    "ERROR pool unsupported"
                } else {
                    "ERROR pool startup"
                });
            }
            let pool = Self {
                shared,
                event: Some(event),
                bsp: avx::Local::default(),
            };
            if pool
                .shared
                .generation
                .compare_exchange(0, IDLE, AcqRel, Acquire)
                .is_ok()
            {
                for _ in 0..10_000 {
                    if pool.shared.arrived.load(Acquire) == APS {
                        return Ok(pool);
                    }
                    boot::stall(Duration::from_micros(100));
                }
            }
            Err("ERROR pool rendezvous")
        }

        pub(crate) fn run(&self, job: &Job<'_>) -> bool {
            self.shared.dispatch(job, &self.bsp)
        }

        pub(crate) fn pair_ids(&self) -> Option<[u32; 3]> {
            self.shared.pair_ids()
        }

        pub(crate) fn pair(
            &self,
            sibling: bool,
            ap: impl FnOnce() + Send,
            bsp: impl FnOnce(),
        ) -> bool {
            self.shared.pair(sibling, ap, bsp)
        }

        // Reserve the leading rows for the GPU. APs alone own the
        // remaining disjoint chunks. The BSP only touches private DMA
        // buffers in its callback. Join even if the GPU path fails.
        #[cfg(feature = "native-generate")]
        pub(crate) fn alongside(
            &self,
            job: &Job<'_>,
            prefix: usize,
            gpu: impl FnOnce() -> Result<(), &'static str>,
        ) -> Result<(), &'static str> {
            let s = &self.shared;
            if s.width != 4
                || job.second.is_some()
                || prefix == 0
                || prefix % 64 != 0
                || job.rows % 64 != 0
                || job.rows.saturating_sub(prefix) < 64 * APS
                || job.finished.load(Relaxed) != 0
                || !s.job.load(Relaxed).is_null()
            {
                return Err("four-pool-shape");
            }
            s.ap_offset.store(prefix, Relaxed);
            s.publish(job, prefix + 64 * APS);
            let result = gpu();
            let good = s.join();
            s.ap_offset.store(0, Relaxed);
            result?;
            if !good || job.finished.load(Acquire) != job.rows - prefix {
                return Err("four-pool");
            }
            Ok(())
        }

        pub(crate) fn stats(&self) -> PoolStats {
            self.shared.stats()
        }

        pub(crate) fn vectors(&self) -> VectorStats {
            self.shared.vectors()
        }
    }

    impl Drop for Pool {
        fn drop(&mut self) {
            self.shared.generation.store(STOP, Release);
            if let Some(mut event) = self.event.take() {
                // Successful non-blocking StartupAllAPs with timeout zero
                // signals only after all callbacks have returned. Do not free
                // their context or close MP Services before this point.
                boot::wait_for_event(core::slice::from_mut(&mut event)).expect("MP completion");
                let _ = boot::close_event(event);
            }
        }
    }

    // The private pool always uses the Qwen4 callback. Field order keeps
    // MP Services open until STOP and the final firmware event have joined.
    #[cfg(feature = "qwen4")]
    pub(crate) struct Q4Pool {
        pool: Pool,
        ids: [u32; 4],
        _mp: boot::ScopedProtocol<MpServices>,
    }

    #[cfg(feature = "qwen4")]
    impl Q4Pool {
        // Four active processors need unique checked APIC IDs. A pairing
        // experiment *also* needs a known physical-core mapping. Some OVMF
        // builds do not describe sibling relationships in ProcessorInfo.
        fn all_ids(mp: &MpServices) -> Option<[u32; 4]> {
            let counts = mp.get_number_of_processors().ok()?;
            let bsp = mp.who_am_i().ok()?;
            if counts.enabled != 4 || counts.total != 4 || bsp >= 4 {
                return None;
            }
            let mut ids = [0u32; 4];
            for i in 0..4 {
                let info = mp.get_processor_info(i).ok()?;
                let id = u8::try_from(info.processor_id).ok()? as u32;
                if !info.is_enabled()
                    || !info.is_healthy()
                    || info.is_bsp() != (i == bsp)
                    || ids[..i].contains(&id)
                {
                    return None;
                }
                ids[i] = id;
            }
            ids.swap(0, bsp);
            ids[1..].sort_unstable();
            (ids[0] == crate::panel::micro::smt::local_id()).then_some(ids)
        }

        pub(crate) fn start(width: usize) -> Result<Self, &'static str> {
            extern "efiapi" fn q4_worker(arg: *mut c_void) {
                // SAFETY: launch retains the Arc through the completion event.
                let shared = unsafe { &*arg.cast::<Shared>() };
                shared.serve_q4(crate::panel::micro::smt::local_id());
            }

            let handle = boot::get_handle_for_protocol::<MpServices>().map_err(|_| "ERROR mp")?;
            let mp = boot::open_protocol_exclusive::<MpServices>(handle).map_err(|_| "ERROR mp")?;
            let ids = crate::panel::micro::smt::pool_ids(&mp)
                .or_else(|| if width == 4 { Self::all_ids(&mp) } else { None })
                .ok_or("Q4 topology")?;
            let mut shared = Shared::new(4);
            shared.routing.expected = Some(ids);
            let pool = Pool::launch(&mp, shared, q4_worker)?;
            // Each AP must have reported an ID from a different expected
            // slot. A mismatch drops the live pool before the protocol.
            if pool.shared.pair_ids().is_none() {
                return Err("ERROR Q4 workers");
            }
            Ok(Self { pool, ids, _mp: mp })
        }

        pub(crate) fn ids(&self) -> [u32; 4] {
            self.ids
        }

        /// BSP and three verified AP IDs. For the two-lane case the
        /// first AP must be on the other physical core.
        /// AP jobs must not allocate or use firmware. All jobs must return
        /// with their local CPU state restored before signalling completion.
        pub(crate) fn run<F: FnOnce() + Send>(&self, jobs: [F; 4]) -> bool {
            self.pool.shared.run_q4(jobs)
        }
    }

    // A small known-answer check before uploading any model. Each lane
    // must process at least one unit. Codes=9, scale=1, all inputs=1.
    pub fn probe() -> Result<(), &'static str> {
        let handle = boot::get_handle_for_protocol::<MpServices>().map_err(|_| "ERROR mp")?;
        let mp = boot::open_protocol_exclusive::<MpServices>(handle).map_err(|_| "ERROR mp")?;
        let pool = Pool::start(&mp, 4)?;
        const ROWS: usize = 256;
        let mut bytes = [0x99u8; ROWS * 20];
        for panel in bytes.chunks_exact_mut(160) {
            for scale in panel[128..].chunks_exact_mut(4) {
                scale.copy_from_slice(&1f32.to_le_bytes());
            }
        }
        let out = [const { AtomicU32::new(0) }; ROWS];
        let job = Job {
            trial: None,
            first: MatrixJob {
                bytes: &bytes,
                output: &out,
            },
            second: None,
            vectors: None,
            block: true,
            inputs: &[Input::new(&[1.; 32])],
            groups: 1,
            rows: ROWS,
            size: 80,
            split: &[],
            leading: &[],
            wide: &[],
            bytesplit: false,
            next: 0.into(),
            finished: 0.into(),
        };
        if !pool.run(&job)
            || pool.stats().rows != [64; 4]
            || out.iter().any(|x| x.load(Relaxed) != 32f32.to_bits())
        {
            return Err("ERROR pool vector");
        }
        #[cfg(feature = "native-generate")]
        {
            // Exercise offset, error cleanup and restoration of four CPU
            // lanes without a GPU, including on the 4-vCPU VM.
            for fail in [true, false] {
                for v in &out {
                    v.store(0, Relaxed);
                }
                job.restart();
                let want = if fail { Err("simulated") } else { Ok(()) };
                let got = pool.alongside(&job, 64, || want);
                if got != want
                    || out[..64].iter().any(|v| v.load(Relaxed) != 0)
                    || out[64..].iter().any(|v| v.load(Relaxed) != 32f32.to_bits())
                {
                    return Err("ERROR pool split");
                }
            }
            job.restart();
            if !pool.run(&job)
                || out.iter().any(|v| v.load(Relaxed) != 32f32.to_bits())
                || pool.stats().rows != [256, 256, 256, 128]
            {
                return Err("ERROR pool resumed");
            }
        }
        #[cfg(feature = "pool-check")]
        {
            // The diagnostic build also checks partial chunks and paired
            // outputs. Never include its scratch or loops in a normal EFI.
            drop(pool);
            for width in [3, 4] {
                let test = Pool::start(&mp, width)?;
                if compare(&test.shared)? != 96 {
                    return Err("ERROR pool coverage");
                }
            }
        }
        Ok(())
    }
}

#[cfg(target_os = "uefi")]
pub use firmware::probe;
#[cfg(target_os = "uefi")]
pub(crate) use firmware::Pool;

// Same 64-row reservations and work queue, OS threads for this experiment.
// Only the owner may dispatch. The three lanes never interact with OpenCL.
#[cfg(nuc_gpu_lab)]
pub(super) struct Pool {
    shared: std::sync::Arc<Shared>,
    threads: Vec<std::thread::JoinHandle<()>>,
    owner: std::marker::PhantomData<std::rc::Rc<()>>,
}

#[cfg(nuc_gpu_lab)]
impl Pool {
    pub(super) fn start(width: usize) -> Option<Self> {
        use std::time::{Duration, Instant};
        if !avx::available() {
            return None;
        }
        let mut pool = Self {
            shared: std::sync::Arc::new(Shared::new(width)),
            threads: Vec::with_capacity(APS),
            owner: std::marker::PhantomData,
        };
        pool.shared.generation.store(IDLE, Release);
        let start = Instant::now();
        for _ in 0..APS {
            let shared = pool.shared.clone();
            pool.threads.push(
                std::thread::Builder::new()
                    .spawn(move || {
                        // A worker may never unwind past a published, borrowed job.
                        let _guard = NoUnwind;
                        shared.serve();
                    })
                    .ok()?,
            );
        }
        while pool.shared.arrived.load(Acquire) != APS {
            if start.elapsed() > Duration::from_secs(5) {
                return None;
            }
            std::thread::yield_now();
        }
        Some(pool)
    }
    pub(super) fn run(&self, job: &Job<'_>) -> bool {
        let _guard = NoUnwind;
        self.shared.dispatch(job, &avx::Local::default())
    }
    pub(super) fn stats(&self) -> PoolStats {
        self.shared.stats()
    }
    pub(super) fn vectors(&self) -> VectorStats {
        self.shared.vectors()
    }
}

#[cfg(nuc_gpu_lab)]
struct NoUnwind;
#[cfg(nuc_gpu_lab)]
impl Drop for NoUnwind {
    fn drop(&mut self) {
        if std::thread::panicking() {
            std::process::abort()
        }
    }
}

#[cfg(nuc_gpu_lab)]
impl Drop for Pool {
    fn drop(&mut self) {
        self.shared.generation.store(STOP, Release);
        for t in self.threads.drain(..) {
            t.join().expect("lab worker stopped");
        }
    }
}

#[cfg(nuc_gpu_lab)]
pub fn check_host_pool() -> Result<usize, &'static str> {
    let pool = Pool::start(4).ok_or("lab pool unavailable")?;
    let _guard = NoUnwind;
    compare(&pool.shared)
}

// The same test runs in OVMF when the host cannot execute AVX2.
#[cfg(any(test, feature = "pool-check", nuc_gpu_lab))]
fn compare(pool: &Shared) -> Result<usize, &'static str> {
    use crate::panel::{Input, MatrixJob};
    use alloc::{vec, vec::Vec};
    use core::sync::atomic::AtomicU32;
    let width = pool.width;
    let mut expected = 0;
    let mut jobs = 0;
    for rows in [16, 64, 208, 256, 272, 656, 2048, 4096] {
        let make = |seed: usize| {
            let mut bytes = vec![0u8; rows * 40];
            for (i, p) in bytes.chunks_exact_mut(160).enumerate() {
                for (j, b) in p[..128].iter_mut().enumerate() {
                    *b = (i * 13 + j * 17 + seed) as u8;
                }
                for (j, b) in p[128..].chunks_exact_mut(4).enumerate() {
                    b.copy_from_slice(&((1 + i + j) as f32 / 333.).to_le_bytes());
                }
            }
            bytes
        };
        let a = make(9);
        let b = make(4);
        for n in [1, 2, 3, 4, 7, 16] {
            let inputs: Vec<_> = (0..n * 2)
                .map(|i| {
                    let x: [f32; 32] =
                        core::array::from_fn(|c| ((i * 13 + c * 5) % 91) as f32 - 37.5);
                    Input::new(&x)
                })
                .collect();
            for pair in [false, true] {
                let out: Vec<_> = (0..rows * n * (1 + pair as usize))
                    .map(|_| AtomicU32::new(0))
                    .collect();
                let job = Job {
                    trial: None,
                    first: MatrixJob {
                        bytes: &a,
                        output: &out[..n * rows],
                    },
                    second: pair.then_some(MatrixJob {
                        bytes: &b,
                        output: &out[n * rows..],
                    }),
                    inputs: &inputs,
                    groups: 2,
                    size: 80,
                    rows,
                    vectors: None,
                    block: true,
                    split: &[],
                    leading: &[],
                    wide: &[],
                    bytesplit: false,
                    next: 0.into(),
                    finished: 0.into(),
                };
                job.worker();
                let reference: Vec<_> = out
                    .iter()
                    .map(|x| x.swap(f32::NAN.to_bits(), Relaxed))
                    .collect();
                job.restart();
                let before = pool.stats();
                if !pool.dispatch(&job, &avx::Local::default())
                    || !out
                        .iter()
                        .zip(reference)
                        .all(|(x, bits)| x.load(Relaxed) == bits)
                {
                    return Err("ERROR pool comparison");
                }
                let after = pool.stats();
                if rows >= width * 64 && (0..width).any(|i| after.rows[i] < before.rows[i] + 64) {
                    return Err("ERROR pool reservation");
                }
                expected += rows * (1 + pair as usize);
                jobs += 1;
                let vectors = pool.vectors();
                if after.rows.iter().sum::<usize>() != expected
                    || vectors.rows != expected
                    || after.overlap > jobs
                    || vectors.entered != jobs * APS + after.bsp_calls
                    || vectors.entered != vectors.restored
                    || (after.rows[BSP] > before.rows[BSP]) != (width == 4 && rows > 192)
                {
                    return Err("ERROR pool accounting");
                }
            }
        }
    }
    Ok(jobs)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::thread;

    struct Stop<'a>(&'a Shared);

    impl Drop for Stop<'_> {
        fn drop(&mut self) {
            self.0.generation.store(STOP, Release);
        }
    }

    const IDS: [u32; 4] = [4, 8, 9, 5];

    fn with_workers(
        width: usize,
        expected: Option<[u32; 4]>,
        observed: [u32; APS],
        body: impl FnOnce(&Shared, [thread::ThreadId; APS]),
    ) {
        with_ap_loop(Shared::serve_as, width, expected, observed, body);
    }

    pub(super) fn with_ap_loop(
        serve: fn(&Shared, u32),
        width: usize,
        expected: Option<[u32; 4]>,
        observed: [u32; APS],
        body: impl FnOnce(&Shared, [thread::ThreadId; APS]),
    ) {
        let mut pool = Shared::new(width);
        pool.routing.expected = expected;
        pool.generation.store(IDLE, Release);
        let pool = &pool;
        thread::scope(|scope| {
            let _stop = Stop(pool);
            let workers = observed.map(|id| scope.spawn(move || serve(pool, id)).thread().id());
            while pool.arrived.load(Acquire) != APS {
                thread::yield_now();
            }
            body(pool, workers);
        });
    }

    #[test]
    fn pair_routes_borrowed_work_by_id_and_rejoins_all_workers() {
        use std::{sync::mpsc, time::Duration};
        with_workers(4, Some(IDS), [5, 9, 8], |pool, workers| {
            assert_eq!(pool.pair_ids(), Some([4, 8, 5]));
            let mut data = [0; 16];
            let (tx, rx) = mpsc::channel();
            for i in 1..=64 {
                let sibling = i % 2 == 0;
                let (left, right) = data.split_at_mut(8);
                assert!(pool.pair(
                    sibling,
                    || {
                        tx.send(thread::current().id()).unwrap();
                        left.fill(i);
                    },
                    || {
                        right.fill(i + 1);
                        let ran = rx.recv_timeout(Duration::from_secs(5)).unwrap();
                        assert_eq!(ran, workers[if sibling { 0 } else { 2 }]);
                        assert!(!pool.pair(false, || unreachable!(), || unreachable!()));
                    }
                ));
                assert_eq!(data[..8], [i; 8]);
                assert_eq!(data[8..], [i + 1; 8]);
                assert_eq!(pool.done.load(Acquire), APS);
                assert!(pool.job.load(Relaxed).is_null());
            }
            assert_eq!(pool.stats().rows, [0; 4]);
            assert_eq!(pool.stats().overlap, 0);
            assert_eq!(pool.vectors().entered, 0);
            if avx::available() {
                assert_eq!(compare(pool), Ok(96));
                assert!(pool.pair(false, || {}, || {}));
            }
        });
    }

    #[test]
    fn pair_rejects_missing_duplicate_and_unexpected_ids_before_publication() {
        for (width, expected, observed) in [
            (4, None, [5, 9, 8]),
            (3, Some(IDS), [5, 9, 8]),
            (4, Some(IDS), [5, 8, 8]),
            (4, Some(IDS), [5, 9, 7]),
            (4, Some(IDS), [5, 9, 4]),
        ] {
            with_workers(width, expected, observed, |pool, _| {
                assert_eq!(pool.pair_ids(), None);
                assert!(!pool.pair(false, || unreachable!(), || unreachable!()));
                assert_eq!(pool.generation.load(Acquire), IDLE);
                if observed == [5, 8, 8] && avx::available() {
                    assert_eq!(compare(pool), Ok(96));
                }
            });
        }
    }

    #[test]
    #[cfg(panic = "unwind")]
    fn pair_joins_on_either_callback_unwinding_and_allows_reuse() {
        use std::panic::{catch_unwind, AssertUnwindSafe};
        with_workers(4, Some(IDS), [8, 9, 5], |pool, _| {
            let mut ran = 0;
            let result = catch_unwind(AssertUnwindSafe(|| {
                pool.pair(false, || ran += 1, || panic!("BSP abort"));
            }));
            assert!(result.is_err());
            assert_eq!(ran, 1);
            assert!(!pool.pair(true, || panic!("AP abort"), || ran += 1));
            assert!(pool.pair(false, || ran += 1, || {}));
            assert_eq!(ran, 3);
            assert_eq!(pool.done.load(Acquire), APS);
        });
    }

    #[test]
    fn never_publish_work_to_an_unarmed_pool() {
        let pool = Shared::new(4);
        pool.serve();
        assert_eq!(pool.generation.load(Acquire), STOP);
        assert_eq!(pool.vectors().entered, 0);
    }

    #[test]
    fn reused_pool_matches_sse2_including_partial_and_fused_matrices() {
        if !avx::available() {
            eprintln!("AVX2 unavailable on host, use nuc-check-pool-panels in QEMU");
            return;
        }
        for width in [3, 4] {
            let pool = Shared::new(width);
            pool.generation.store(IDLE, Release);
            thread::scope(|scope| {
                for _ in 0..APS {
                    scope.spawn(|| pool.serve());
                }
                let _stop = Stop(&pool);
                assert_eq!(compare(&pool), Ok(96));
            });
        }
    }
}

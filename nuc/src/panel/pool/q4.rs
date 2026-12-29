//! A generation borrows one private callback per logical CPU. The BSP
//! publishes an array in topology order, independent of AP startup order.
use super::{Shared, APS, STOP};
use core::{
    ffi::c_void,
    ptr,
    sync::atomic::{AtomicPtr, Ordering::*},
};

struct Task {
    slots: [AtomicPtr<c_void>; APS],
    invoke: unsafe fn(*mut c_void) -> bool,
}

unsafe fn invoke<F: FnOnce() + Send>(slot: *mut c_void) -> bool {
    // SAFETY: each registered AP owns exactly its own Option<F>. Its
    // lifetime (including anything borrowed by F) extends through Join.
    let Some(job) = (unsafe { (*slot.cast::<Option<F>>()).take() }) else {
        return false;
    };
    #[cfg(test)]
    if std::panic::catch_unwind(std::panic::AssertUnwindSafe(job)).is_err() {
        return false;
    }
    #[cfg(not(test))]
    job(); // No unwinding on EFI.
    true
}

impl Shared {
    pub(super) fn serve_q4(&self, id: u32) {
        let index = self
            .routing
            .expected
            .and_then(|ids| ids[1..].iter().position(|&ap| ap == id));
        self.serve_with(id, |_| {
            let Some(i) = index else { return };
            // SAFETY: Q4Pool publishes only Tasks to this AP loop. The
            // generation acquire precedes this load, and the BSP joins all
            // three APs before the stack frame or any slot can be reused.
            let task = unsafe { &*self.job.load(Relaxed).cast::<Task>() };
            let slot = &task.slots[i];
            let work = slot.load(Relaxed);
            // SAFETY: pair_ids checks all three unique IDs before first
            // publication. Each AP handles the generation exactly once.
            if !work.is_null() && unsafe { (task.invoke)(work) } {
                // Acknowledging the generation alone doesn't prove the
                // callback ran. Only a normal return clears its slot.
                slot.store(ptr::null_mut(), Relaxed);
            }
        });
    }

    pub(super) fn run_q4<F: FnOnce() + Send>(&self, jobs: [F; 4]) -> bool {
        if self.pair_ids().is_none() || self.generation.load(Relaxed) == STOP - 1 {
            return false;
        }
        let [bsp, a, b, c] = jobs;
        let mut slots = [Some(a), Some(b), Some(c)];
        let task = Task {
            slots: slots
                .each_mut()
                .map(|v| AtomicPtr::new(ptr::from_mut(v).cast())),
            invoke: invoke::<F>,
        };
        // Only the BSP publishes. A nested run must not reset the outer
        // generation's counter or overwrite any of its borrowed pointers.
        if self
            .job
            .compare_exchange(
                ptr::null_mut(),
                ptr::from_ref(&task).cast_mut().cast(),
                AcqRel,
                Relaxed,
            )
            .is_err()
        {
            return false;
        }
        self.done.store(0, Relaxed);
        self.generation.fetch_add(1, Release);
        // Declared after task and slots, so an unwinding host BSP also
        // waits for every reader before dropping either borrowed local.
        let join = Join(self);
        bsp();
        drop(join);
        task.slots.iter().all(|slot| slot.load(Relaxed).is_null())
    }
}

struct Join<'a>(&'a Shared);

impl Drop for Join<'_> {
    fn drop(&mut self) {
        // A timeout could leave an AP writing through a borrowed slice.
        self.0.wait_for_aps();
        self.0.job.store(ptr::null_mut(), Release);
    }
}

#[cfg(test)]
mod tests {
    use super::super::{tests::with_ap_loop, IDLE};
    use super::*;
    use std::thread;

    const IDS: [u32; 4] = [4, 8, 9, 5];

    #[test]
    fn q4_matches_borrowed_jobs_to_topology_and_rejects_nested_work() {
        with_ap_loop(Shared::serve_q4, 4, Some(IDS), [5, 9, 8], |pool, aps| {
            let owner = thread::current().id();
            let mut rows = [(0, None); 4];
            for n in 1..=64 {
                let jobs = rows.each_mut().map(|row| {
                    move || {
                        row.0 += 1;
                        row.1 = Some(thread::current().id());
                        if row.1 == Some(owner) {
                            assert!(!pool.run_q4([|| unreachable!(); 4]));
                        }
                    }
                });
                assert!(pool.run_q4(jobs));
                assert_eq!(
                    rows,
                    [owner, aps[2], aps[1], aps[0]].map(|id| (n, Some(id)))
                );
                assert_eq!(pool.done.load(Acquire), APS);
                assert!(pool.job.load(Relaxed).is_null());
            }
            // Two useful jobs plus two no-ops still require all three APs
            // to acknowledge the generation.
            let mut seen = [None; 4];
            let mut slots = seen.iter_mut();
            let jobs = [true, true, false, false].map(|active| {
                let slot = slots.next().unwrap();
                move || {
                    if active {
                        *slot = Some(thread::current().id());
                    }
                }
            });
            assert!(pool.run_q4(jobs));
            assert_eq!(seen, [Some(owner), Some(aps[2]), None, None]);
            assert_eq!(pool.done.load(Acquire), APS);
        });
    }

    #[test]
    fn q4_bad_or_missing_registration_never_publishes_a_callback() {
        for (width, expected, observed) in [
            (4, None, [8, 9, 5]),
            (3, Some(IDS), [8, 9, 5]),
            (4, Some(IDS), [8, 8, 5]),
            (4, Some(IDS), [8, 9, 4]),
            (4, Some(IDS), [8, 9, 7]),
        ] {
            with_ap_loop(Shared::serve_q4, width, expected, observed, |pool, _| {
                assert!(!pool.run_q4([|| unreachable!(); 4]));
                assert_eq!(pool.generation.load(Acquire), IDLE);
                assert!(pool.job.load(Relaxed).is_null());
            });
        }
    }

    #[test]
    #[cfg(panic = "unwind")]
    fn q4_rejoins_on_each_lane_failure_and_can_be_reused() {
        use std::panic::{catch_unwind, AssertUnwindSafe};
        with_ap_loop(Shared::serve_q4, 4, Some(IDS), [9, 8, 5], |pool, _| {
            for failed in 0..4 {
                let mut ran = [false; 4];
                let mut slots = ran.iter_mut();
                let jobs = [0, 1, 2, 3].map(|lane| {
                    let slot = slots.next().unwrap();
                    move || {
                        assert_ne!(lane, failed);
                        *slot = true;
                    }
                });
                let result = catch_unwind(AssertUnwindSafe(|| pool.run_q4(jobs)));
                if failed == 0 {
                    assert!(result.is_err());
                } else {
                    assert!(!result.unwrap());
                }
                assert_eq!(ran, [0, 1, 2, 3].map(|i| i != failed));
                assert_eq!(pool.done.load(Acquire), APS);
                assert!(pool.job.load(Relaxed).is_null());
                assert!(pool.run_q4([|| {}; 4]));
            }
        });
    }
}

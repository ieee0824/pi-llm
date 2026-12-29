//! One scoped callback on a selected AP, one on the publishing BSP.
//! No matrix work, vector counters or MP Services calls in this path.
use super::{Shared, APS, STOP};
use core::{
    ffi::c_void,
    ptr,
    sync::atomic::{AtomicBool, AtomicPtr, AtomicUsize, Ordering::*},
};

#[derive(Default)]
pub(super) struct Routing {
    // BSP, two threads of the other core, BSP's sibling (see micro::smt).
    pub(super) expected: Option<[u32; 4]>,
    seen: AtomicUsize,
    paired: AtomicBool,
}

impl Routing {
    pub(super) fn register(&self, id: u32) {
        if let Some(ids) = self.expected {
            if let Some(i) = ids[1..].iter().position(|&v| v == id) {
                // Published by the worker's subsequent arrived increment.
                // Duplicate, missing and unknown IDs cannot fill all bits.
                self.seen.fetch_or(1 << i, Relaxed);
            }
        }
    }
}

struct Task {
    target: u32,
    slot: AtomicPtr<c_void>,
    invoke: unsafe fn(*mut c_void),
    completed: AtomicBool,
}

unsafe fn invoke<F: FnOnce() + Send>(ptr: *mut c_void) {
    // SAFETY: the unique winner of slot.swap owns the initialized Option<F>
    // until its release of done. Taking leaves an empty slot for the BSP.
    let work = unsafe { (*ptr.cast::<Option<F>>()).take() }.expect("claimed AP callback");
    work();
}

impl Shared {
    pub(super) fn pair_ids(&self) -> Option<[u32; 3]> {
        let [bsp, other, _, sibling] = self.routing.expected?;
        if self.width != APS + 1
            || self.arrived.load(Acquire) != APS
            || self.routing.seen.load(Relaxed) != (1 << APS) - 1
            || matches!(self.generation.load(Acquire), 0 | STOP)
        {
            return None;
        }
        Some([bsp, other, sibling])
    }

    #[inline]
    pub(super) fn serve_pair(&self, id: u32) -> bool {
        if !self.routing.paired.load(Relaxed) {
            return false;
        }
        // SAFETY: a paired generation publishes a Task, kept on the BSP
        // stack until all three APs acknowledge this generation.
        let task = unsafe { &*self.job.load(Relaxed).cast::<Task>() };
        if task.target == id {
            let slot = task.slot.swap(ptr::null_mut(), Relaxed);
            if !slot.is_null() {
                // SAFETY: only this AP claimed the matching type-erased
                // closure. The BSP cannot touch the slot until it joins.
                let call = || unsafe { (task.invoke)(slot) };
                #[cfg(test)]
                if std::panic::catch_unwind(std::panic::AssertUnwindSafe(call)).is_err() {
                    return true;
                }
                #[cfg(not(test))]
                call(); // EFI does not unwind.
                task.completed.store(true, Relaxed);
            }
        }
        true
    }

    pub(super) fn pair<F: FnOnce() + Send>(
        &self,
        sibling: bool,
        ap: F,
        bsp: impl FnOnce(),
    ) -> bool {
        let Some([_, other, same]) = self.pair_ids() else {
            return false;
        };
        let mut slot = Some(ap);
        let task = Task {
            target: if sibling { same } else { other },
            slot: AtomicPtr::new(ptr::from_mut(&mut slot).cast()),
            invoke: invoke::<F>,
            completed: false.into(),
        };
        // The only producer is the BSP. Reject nested dispatch, including
        // from its callback, before modifying any state of the active job.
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
        self.routing.paired.store(true, Relaxed);
        self.generation.fetch_add(1, Release);
        // Declare after both stack locals so even a host BSP unwind cannot
        // end their lifetimes before the APs have stopped using them.
        let join = Join(self);
        bsp();
        drop(join);
        task.completed.load(Relaxed)
    }
}

struct Join<'a>(&'a Shared);

impl Drop for Join<'_> {
    fn drop(&mut self) {
        // A timeout would leave borrowed memory live on another processor.
        self.0.wait_for_aps();
        self.0.routing.paired.store(false, Relaxed);
        self.0.job.store(ptr::null_mut(), Release);
    }
}

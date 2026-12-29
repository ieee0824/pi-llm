//! The simulated completion here exercises cleanup only. It is not a GPU.
use super::*;
#[cfg(feature = "native-surface")]
mod surface;
use std::{cell::RefCell, collections::BTreeMap, rc::Rc};

#[cfg(feature = "native-stream")]
#[test]
fn stream_samples_cannot_write_global_cache_policy() {
    use head::weights::{Cache, REGS};
    let mut b = Mock::cold();
    for (i, reg) in REGS.into_iter().enumerate() {
        assert!(allowed_read(reg) && !allowed_write(reg));
        b.regs.insert(reg, 0x1100 + i as u32);
    }
    assert_eq!(
        Cache::sample(&mut b).0,
        core::array::from_fn(|i| 0x1100 + i as u32)
    );
    assert!(b.writes.is_empty());
    for reg in head::weights::RPS {
        assert!(allowed_read(reg) && !allowed_write(reg));
    }
    assert!(!allowed_read(0x4004) && !allowed_read(0xb02c));
}

struct Mem(RefCell<Vec<u32>>);
impl Buffer for Mem {
    fn word(&self, i: usize) -> u32 {
        self.0.borrow()[i]
    }
}
#[derive(Default)]
struct Mock {
    ram: Option<Rc<Mem>>,
    regs: BTreeMap<u64, u32>,
    pt: BTreeMap<u64, u64>,
    writes: Vec<(u64, u64)>,
    fail_at: usize,
    race_at: usize,
    timeout: bool,
    pending: bool,
    page_fault: bool,
    bad_math: bool,
    bad_tag: bool,
    hit_guard: bool,
}
impl Mock {
    fn cold() -> Self {
        Self {
            regs: BTreeMap::from([(STATUS, 1), (CSB, 0x7007), (MI, 0x200)]),
            pt: BTreeMap::from([(PTE_BASE, 0x1234_5001)]),
            ..Self::default()
        }
    }
    fn record(&mut self, offset: u64, v: u64) -> Result<()> {
        self.writes.push((offset, v));
        if self.writes.len() == self.fail_at {
            Err("posted-error")
        } else {
            Ok(())
        }
    }
    fn clean(&self) {
        assert_eq!(self.pt, BTreeMap::from([(PTE_BASE, 0x1234_5001)]));
        for r in [SQ, SQ + 4, HWS] {
            assert_eq!(self.regs.get(&r).copied().unwrap_or(0), 0);
        }
    }
}
impl Bus for Mock {
    #[cfg(feature = "native-rated")]
    fn issue_rate(&mut self, request: rated::Request) -> Result<()> {
        let value = request.word();
        self.regs.insert(rated::REQUEST, value);
        self.record(rated::REQUEST, u64::from(value))
    }
    fn pte(&mut self, r: u64) -> Result<u64> {
        assert!(pte_access(r, false));
        Ok(self.pt.get(&r).copied().unwrap_or(0))
    }
    fn write_pte(&mut self, r: u64, v: u64) -> Result<()> {
        assert!(pte_access(r, true));
        if v == 0 {
            self.pt.remove(&r);
        } else if self.writes.len() + 1 == self.race_at {
            self.pt.insert(r, 0xaabb_c001);
        } else {
            self.pt.insert(r, v);
        }
        self.record(r, v)
    }
    fn reg(&mut self, r: u64) -> Result<u32> {
        assert!(allowed_read(r));
        Ok(self.regs.get(&r).copied().unwrap_or(0))
    }
    fn set(&mut self, r: u64, v: u32) -> Result<()> {
        assert!(allowed_write(r));
        if r == LOAD {
            assert_eq!(v, 1);
            if self.page_fault {
                self.regs.insert(FAULT, 1);
            }
            if !self.timeout {
                self.regs.insert(CSB, 0x7001);
                self.regs
                    .insert(STATUS, if self.pending { 0x40000001 } else { 0x18001 });
                let mut data = self.ram.as_ref().unwrap().0.borrow_mut();
                for (g, val) in [524288i64, -524272, 0].into_iter().enumerate() {
                    let pos = image::at(g);
                    data[pos] = val as u32;
                    data[pos + 1] = (val >> 32) as u32;
                    data[pos + 2] = stream::TAG;
                }
                if self.bad_math {
                    data[image::at(1) + 1] ^= 1;
                }
                if self.bad_tag {
                    data[image::at(2) + 2] = 0;
                }
                if self.hit_guard {
                    data[image::at(0) - 1] ^= 1;
                }
            }
        } else if r != SYNC {
            self.regs.insert(r, v);
        }
        self.record(r, v as u64)
    }
    fn drain(&mut self) -> Result<()> {
        Ok(())
    }
    fn pause(&mut self) {}
}

fn setup() -> (Mock, Image, Rc<Mem>) {
    let mut bus = Mock::cold();
    let w = select(&mut bus, &mut Survey::default()).unwrap();
    let image = Image::new(w, 0x1234_5600_00).unwrap();
    let mem = Rc::new(Mem(RefCell::new(image.words.clone())));
    bus.ram = Some(mem.clone());
    (bus, image, mem)
}

#[test]
fn restricted_bar_offsets_and_no_existing_mappings() {
    for a in [
        0, 4, 0x2030, 0x229c, 0x20c8, 0x2234, 0x209c, 0xa188, 0x10100c,
    ] {
        assert!(!allowed_write(a));
    }
    for a in [0, 4, PTE_BASE, PTE_BASE + 4096, 16 << 20, u64::MAX] {
        assert!(!pte_access(a, true));
    }
    let mut b = Mock::cold();
    for (i, base) in WINDOWS.into_iter().enumerate() {
        let w = Window(base);
        for at in [w.pte(0) - 8, w.pte(PAGES)] {
            assert!(pte_access(at, false));
            assert!(!pte_access(at, true));
        }
        assert_eq!(select(&mut b, &mut Survey::default()), Ok(w));
        b.pt.insert(w.pte(i), 0x1001);
    }
    assert_eq!(
        select(&mut b, &mut Survey::default()),
        Err("no-empty-window")
    );
    b.pt.remove(&PTE_BASE);
    assert_eq!(
        select(&mut b, &mut Survey::default()),
        Err("no-ggtt-witness")
    );
    assert!(b.writes.is_empty());
}
#[test]
fn context_and_ring_layout() {
    let (_, im, mem) = setup();
    assert_eq!(im.window.addr(), 0x6000_0000);
    assert_eq!(im.expected, [524288, -524272, 0]);
    assert_eq!(im.descriptor(), 0x20_6000_4119);
    assert_eq!(im.pte(95), 0x1234_5bf0_01);
    assert_eq!(im.tail % 64, 0);
    assert!(im.tail < 4 * 4096 - 128);
    let state = &im.words[(CONTEXT + 1) * PAGE_WORDS..];
    assert_eq!(state[1], 0x11081019);
    assert_eq!(state[7], im.tail);
    assert_eq!(state[9], 0x6004_8000);
    assert_eq!(state[11], 0x3001);
    assert_eq!(state[0x31], 0x12);
    assert_eq!(state[0x33], 0x345b0000);
    assert_eq!(mem.word(image::at(0)), GUARD);
    for a in [0, 1, 4097, u64::MAX, (1 << 39) - (BYTES as u64) + 4096] {
        assert!(Image::new(im.window, a).is_err());
    }
    assert!(Image::new(Window(0x12345000), 4096).is_err());
    assert!(Image::new(im.window, (1 << 39) - (BYTES as u64)).is_ok());
}
#[test]
fn require_cold_state_and_moving_timestamp() {
    let mut s = Snapshot {
        active: [1, 1],
        samples: [0, 7, 0, 0, 0, 0, 0, 0x200, 1, 0, 0, 0x7007, 12, 13, 0],
        ..Default::default()
    };
    Idle::default().snapshot(&s).unwrap();
    for i in 0..15 {
        s.samples[i] ^= 1;
        assert_eq!(Idle::default().snapshot(&s), Err("non-pristine-rcs"));
        s.samples[i] ^= 1;
    }
}
#[test]
fn late_activity_or_changed_window_must_not_write() {
    for reg in [
        STATUS,
        CSB,
        MI,
        HWS,
        SQ,
        SQ + 60,
        0x2034,
        0x2030,
        0x2038,
        0x203c,
        0x229c,
    ] {
        let (mut b, im, ram) = setup();
        b.regs.insert(reg, 7);
        assert!(run(&mut b, &*ram, &im, true, &mut Trial::default()).is_err());
        assert!(b.writes.is_empty());
    }
    let (mut b, im, ram) = setup();
    b.pt.insert(im.window.pte(58), 0xabcd_1001);
    assert_eq!(
        run(&mut b, &*ram, &im, true, &mut Trial::default()),
        Err("window-changed")
    );
    b.pt.remove(&im.window.pte(58));
    ram.0.borrow_mut()[COMMANDS * PAGE_WORDS + 1] ^= 1;
    assert_eq!(
        run(&mut b, &*ram, &im, true, &mut Trial::default()),
        Err("buffer-changed")
    );
    assert!(b.writes.is_empty());
}
#[test]
fn map_then_unmap_never_submits() {
    let (mut b, im, ram) = setup();
    let mut t = Trial::default();
    run(&mut b, &*ram, &im, false, &mut t).unwrap();
    assert_eq!((t.bound, t.detached), (PAGES, PAGES));
    assert!(!t.pinned && !t.submitted && !t.drained);
    assert!(b.writes.iter().all(|&(r, _)| r == SYNC || r >= PTE_BASE));
    b.clean();
}
#[test]
fn posted_failures_before_doorbell_undo_even_last_entry() {
    let (mut b, im, ram) = setup();
    for n in 1..=PAGES + 4 {
        b.writes.clear();
        b.fail_at = n;
        let mut t = Trial::default();
        assert_eq!(run(&mut b, &*ram, &im, true, &mut t), Err("posted-error"));
        assert!(!t.pinned && !t.submitted);
        b.clean();
    }
}
#[test]
fn preserve_foreign_entry_and_pin_on_uncertain_cleanup() {
    let (mut b, im, ram) = setup();
    b.race_at = 9;
    let mut t = Trial::default();
    assert_eq!(run(&mut b, &*ram, &im, true, &mut t), Err("pte-cleanup"));
    assert_eq!(b.pt.get(&im.window.pte(8)), Some(&0xaabb_c001));
    assert!(t.pinned && !t.submitted);
    for n in PAGES + 2..=2 * PAGES + 2 {
        let (mut b, im, ram) = setup();
        b.fail_at = n;
        let mut t = Trial::default();
        assert!(run(&mut b, &*ram, &im, false, &mut t).is_err());
        assert!(t.pinned && !t.submitted);
    }
}
#[test]
fn no_release_on_uncertain_submission() {
    for kind in 0..5 {
        let (mut b, im, ram) = setup();
        match kind {
            0 => b.fail_at = PAGES + 5,
            1 => b.timeout = true,
            2 => b.bad_tag = true,
            3 => b.page_fault = true,
            _ => b.pending = true,
        }
        let mut t = Trial::default();
        assert!(run(&mut b, &*ram, &im, true, &mut t).is_err());
        assert!(t.pinned && t.submitted && !t.drained);
        assert_eq!(t.detached, 0);
        assert_eq!(b.pt.len(), PAGES + 1);
        assert_eq!(b.writes.last(), Some(&(LOAD, 1)));
        assert_eq!(run(&mut b, &*ram, &im, true, &mut t), Err("trial-reuse"));
    }
}
#[test]
fn simulated_completion_checks_full_signed_results_and_guard() {
    for kind in 0..3 {
        let (mut b, im, ram) = setup();
        b.bad_math = kind == 1;
        b.hit_guard = kind == 2;
        let mut t = Trial::default();
        let res = run(&mut b, &*ram, &im, true, &mut t);
        assert_eq!(
            res,
            [Ok(()), Err("arithmetic-mismatch"), Err("buffer-changed")][kind]
        );
        assert!(t.submitted && t.drained && !t.pinned);
        assert_eq!((t.bound, t.detached, t.polls), (PAGES, PAGES, 4));
        b.clean();
    }
}

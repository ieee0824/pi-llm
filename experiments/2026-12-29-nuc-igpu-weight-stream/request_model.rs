//! Host-only fault model. No register I/O, addresses, network, unsafe or EFI linkage.
//! Run as tests with rustc --edition 2021 --test request_model.rs.
#![forbid(unsafe_code)]
#![cfg(test)]

type Result<T> = core::result::Result<T, &'static str>;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
struct State {
    capability: u32,
    efficient: u32,
    controller: u32,
    request: u32,
}

#[derive(Clone, Copy)]
enum Level {
    Mid,
    Rated,
}

impl State {
    fn intended(self, level: Level) -> Option<u32> {
        // Conservative, TGL i3-1115G4 only. Exclude other owners and
        // unknown policy flags. 50 MHz per cap unit, 50/3 per request unit.
        let min = (self.capability >> 16) & 255;
        let efficient = (self.efficient >> 8) & 255;
        let max = self.capability & 255;
        let old = self.request >> 23;
        let target = match level {
            Level::Mid => 12,
            Level::Rated => max,
        };
        if self.controller != 1
            || min == 0
            || !(min..=25).contains(&max)
            || !(min..=max).contains(&efficient)
            || !(min..=max).contains(&target)
            || self.request != old << 23
            || old != 0 && !(min * 3..=max * 3).contains(&old)
            || old >= target * 3
        {
            return None;
        }
        Some((target * 3) << 23)
    }
}

#[derive(Debug, Default, PartialEq)]
enum Fault {
    #[default]
    None,
    Read(usize),
    Before(usize),
    Posted(usize),
    Ignored(usize),
    Transfer,
    Failure,
    Busy,
    LostAfterSubmit,
    NoRestore,
}

struct Mock {
    state: State,
    fault: Fault,
    reads: usize,
    writes: Vec<u32>,
    ran: bool,
}

impl Mock {
    fn new(fault: Fault) -> Self {
        Self {
            state: State {
                capability: 4 << 16 | 25,
                efficient: 14 << 8,
                controller: 1,
                request: 12 << 23,
            },
            fault,
            reads: 0,
            writes: vec![],
            ran: false,
        }
    }

    fn observe(&mut self) -> Result<State> {
        self.reads += 1;
        if self.fault == Fault::Busy
            || self.fault == Fault::Read(self.reads)
            || self.fault == Fault::LostAfterSubmit && self.ran
        {
            Err("unreadable")
        } else {
            Ok(self.state)
        }
    }

    fn set(&mut self, request: u32) -> Result<()> {
        self.writes.push(request);
        let i = self.writes.len();
        if self.fault == Fault::Before(i) {
            return Err("pre");
        }
        if self.fault != Fault::Ignored(i) && !(self.fault == Fault::NoRestore && i > 1) {
            self.state.request = request;
        }
        if self.fault == Fault::Posted(i) {
            return Err("posted");
        }
        Ok(())
    }

    fn submit(&mut self) -> Result<()> {
        self.ran = true;
        if self.fault == Fault::Transfer {
            self.state.request = 24 << 23;
        }
        if self.fault == Fault::Failure {
            return Err("submission");
        }
        Ok(())
    }
}

// Ensure cleanup is also attempted after a posted write returns an error.
// A single missed read can be retried. A different observed owner or
// persistent uncertainty must not be reported as a successful rollback.
fn run(mock: &mut Mock, first: State, level: Level) -> Result<()> {
    let request = first.intended(level).ok_or("unsupported")?;
    if mock.observe()? != first {
        return Err("changed");
    }
    let armed = State { request, ..first };
    let result = (|| {
        mock.set(request)?;
        if mock.observe()? != armed {
            return Err("not-applied");
        }
        mock.submit()
    })();
    let mut interrupted = false;
    let mut restoring = false;
    for _ in 0..3 {
        match mock.observe() {
            Ok(s) if s == first => {
                return if interrupted {
                    Err("transient")
                } else {
                    result
                };
            }
            Ok(s) if s == armed => {
                // A promised restore which still reads back the new value
                // is a fault even if a subsequent attempt succeeds.
                interrupted |= restoring;
                restoring = true;
                if mock.set(first.request).is_err() {
                    interrupted = true;
                }
            }
            Ok(_) => return Err("ownership"),
            Err(_) => interrupted = true,
        }
    }
    Err("unverified")
}

#[test]
fn targets_and_original_recover_exactly() {
    for (level, code) in [(Level::Mid, 36), (Level::Rated, 75)] {
        for old in [0, 12, 21] {
            let mut m = Mock::new(Fault::None);
            m.state.request = old << 23;
            let s = m.state;
            assert_eq!(run(&mut m, s, level), Ok(()));
            assert!(m.ran);
            assert_eq!(m.state, s);
            assert_eq!(m.writes, [code << 23, s.request]);
        }
    }
}

#[test]
fn invalid_raw_values_and_changes_do_not_touch_state() {
    let mut m = Mock::new(Fault::None);
    let s = m.state;
    for controller in [0, 2, 0x100, 0x80000000, u32::MAX] {
        assert!(State { controller, ..s }.intended(Level::Rated).is_none());
    }
    for request in [1, 10 << 23, 75 << 23, 0x80000000, u32::MAX] {
        assert!(State { request, ..s }.intended(Level::Rated).is_none());
    }
    for capability in [0, 1, 4 << 16 | 26, 15 << 16 | 24, u32::MAX] {
        assert!(State { capability, ..s }.intended(Level::Rated).is_none());
    }
    m.state.request = 24 << 23;
    assert_eq!(run(&mut m, s, Level::Mid), Err("changed"));
    assert!(m.writes.is_empty() && !m.ran);
}

#[test]
fn isolated_errors_never_leave_the_candidate_active() {
    for fault in [
        Fault::Read(1),
        Fault::Read(2),
        Fault::Read(3),
        Fault::Read(4),
        Fault::Before(1),
        Fault::Before(2),
        Fault::Posted(1),
        Fault::Posted(2),
        Fault::Ignored(1),
        Fault::Ignored(2),
        Fault::Failure,
        Fault::Busy,
    ] {
        let mut m = Mock::new(fault);
        let s = m.state;
        let result = run(&mut m, s, Level::Rated);
        assert_eq!(m.state, s, "{:?}", m.fault);
        assert!(result.is_err(), "{:?}", m.fault);
        if matches!(
            m.fault,
            Fault::Posted(1) | Fault::Read(2) | Fault::Ignored(1)
        ) {
            assert!(!m.ran);
        }
    }
}

#[test]
fn persistent_ambiguity_is_a_bounded_error() {
    for failure in [Fault::LostAfterSubmit, Fault::NoRestore] {
        let mut m = Mock::new(failure);
        let s = m.state;
        assert_eq!(run(&mut m, s, Level::Mid), Err("unverified"));
        assert_eq!(m.reads, 5);
        assert_ne!(m.state, s);
        assert_eq!(
            m.writes.len(),
            if m.fault == Fault::LostAfterSubmit {
                1
            } else {
                4
            }
        );
    }
}

#[test]
fn unknown_state_is_never_clobbered() {
    let mut m = Mock::new(Fault::Transfer);
    let s = m.state;
    assert_eq!(run(&mut m, s, Level::Mid), Err("ownership"));
    assert_eq!(m.state.request, 24 << 23);
    assert_eq!(m.writes.len(), 1);
}

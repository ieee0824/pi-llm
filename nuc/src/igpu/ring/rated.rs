//! Bounded TGL GT request during a full, warm HEAD dispatch only.
//! No control registers, power limits, thresholds or GuC firmware changes.
//! i915 v6.12 intel_rps.c gen6_rps_set / gen6_rps_get_freq_caps.
use super::{head::weights::Policy, Bus, Result};
pub(in crate::igpu) const GUC_STATUS: u64 = 0xc000;
pub(in crate::igpu) const REQUEST: u64 = 0xa008;

/// Only this module can construct this value. The generic MMIO write
/// allowlist never includes RPNSWREQ, including in native-rated builds.
pub(in crate::igpu) struct Request(u32);
impl Request {
    pub(in crate::igpu) fn word(self) -> u32 {
        self.0
    }
}
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub(in crate::igpu) enum Level {
    #[default]
    Stock,
    Mid,
    Rated,
}
impl Level {
    pub(in crate::igpu) fn name(self) -> &'static str {
        match self {
            Self::Stock => "stock",
            Self::Mid => "mid",
            Self::Rated => "rated",
        }
    }
    pub(in crate::igpu) fn select(name: &str) -> Option<(Self, Policy)> {
        match name {
            "mid" => Some((Self::Mid, Policy::Base)),
            #[cfg(feature = "native-share")]
            s if super::head::share::Mode::named(s).is_some() => Some((Self::Rated, Policy::Base)),
            "rated" | "ratedlow" | "ratedone" | "ratedtwo" => Some((Self::Rated, Policy::Base)),
            _ => name
                .strip_prefix("rated")
                .and_then(Policy::named)
                .filter(|p| *p != Policy::Base)
                .map(|p| (Self::Rated, p)),
        }
    }
}
#[derive(Debug, Default, Clone, Copy)]
pub(in crate::igpu) struct Record {
    pub level: Level,
    pub previous: Option<State>,
    pub initial: Option<State>,
    pub target: Option<u32>,
    pub applied: Option<u32>,
    pub restored: Option<u32>,
}
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(in crate::igpu) struct State {
    capability: u32,
    control: u32,
    pub controller: u32,
    pub request: u32,
}
impl State {
    // GEN10_FREQ_INFO_REC (second word) is a live recommendation. On
    // TGL it varied even with stock clocks. It is neither the requested
    // value nor an ownership marker. Never let it suppress a restore.
    pub(in crate::igpu) fn from_regs(
        [capability, _, request, control]: [u32; 4],
        controller: u32,
    ) -> Self {
        Self {
            capability,
            request,
            control,
            controller,
        }
    }
    pub(in crate::igpu) fn intended(self, level: Level) -> Option<u32> {
        // Conservative, TGL i3-1115G4 only. Exclude other owners and
        // unknown policy flags. 50 MHz per cap unit, 50/3 per request unit.
        let min = (self.capability >> 16) & 255;
        let max = self.capability & 255;
        let old = self.request >> 23;
        let target = match level {
            Level::Stock => return None,
            Level::Mid => 12,
            Level::Rated => max,
        };
        if self.controller != 1
            || min == 0
            || !(min..=25).contains(&max)
            || self.control == u32::MAX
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

trait Io {
    fn observe(&mut self) -> Result<State>;
    fn issue(&mut self, request: Request) -> Result<()>;
}
impl<B: Bus> Io for B {
    fn observe(&mut self) -> Result<State> {
        let [cap, _, req, ctl] = super::head::weights::RPS;
        Ok(State::from_regs(
            [self.reg(cap)?, 0, self.reg(req)?, self.reg(ctl)?],
            self.reg(GUC_STATUS)?,
        ))
    }
    fn issue(&mut self, request: Request) -> Result<()> {
        self.issue_rate(request)
    }
}
pub(super) fn during<B: Bus>(
    bus: &mut B,
    record: &mut Record,
    submit: impl FnOnce(&mut B) -> Result<()>,
) -> Result<()> {
    let first = record.initial.ok_or("rate-missing")?;
    if record.level == Level::Stock || record.previous != Some(first) {
        return Err("rate-changed");
    }
    bounded(bus, first, record, submit)
}
// Ensure cleanup is also attempted after a posted write returns an error.
// A single missed read can be retried. A different observed owner or
// persistent uncertainty must not be reported as a successful rollback.
fn bounded<B: Io>(
    bus: &mut B,
    first: State,
    record: &mut Record,
    submit: impl FnOnce(&mut B) -> Result<()>,
) -> Result<()> {
    let level = record.level;
    let request = first.intended(level).ok_or("unsupported")?;
    if bus.observe()? != first {
        return Err("changed");
    }
    let armed = State { request, ..first };
    let result = (|| {
        record.target = Some(request);
        bus.issue(Request(request))?;
        if bus.observe()? != armed {
            return Err("not-applied");
        }
        record.applied = Some(request);
        submit(bus)
    })();
    let mut interrupted = false;
    let mut restoring = false;
    for _ in 0..3 {
        match bus.observe() {
            Ok(s) if s == first => {
                record.restored = Some(s.request);
                return if interrupted || (!restoring && record.applied.is_some()) {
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
                if bus.issue(Request(first.request)).is_err() {
                    interrupted = true;
                }
            }
            Ok(_) => return Err("ownership"),
            Err(_) => interrupted = true,
        }
    }
    Err("unverified")
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::{vec, vec::Vec};
    fn run(mock: &mut Mock, first: State, level: Level) -> Result<()> {
        let mut r = Record {
            level,
            ..Default::default()
        };
        let result = bounded(mock, first, &mut r, Mock::submit);
        if result.is_ok() {
            assert_eq!(r.target, first.intended(level));
            assert_eq!(r.applied, r.target);
            assert_eq!(r.restored, Some(first.request));
        }
        result
    }
    #[test]
    fn no_general_register_writes_or_user_clock_values() {
        assert!(!super::super::allowed_write(REQUEST));
        assert!(super::super::allowed_read(GUC_STATUS) && !super::super::allowed_write(GUC_STATUS));
        for name in [
            "ratedbase",
            "ratedrated",
            "max",
            "midhuge",
            "mid ",
            "rated1250",
            "rated direct",
            "rated01",
        ] {
            assert!(Level::select(name).is_none());
        }
        assert_eq!(
            Level::select("rateddirecthuge"),
            Some((Level::Rated, Policy::DirectHuge))
        );
        assert_eq!(Level::select("mid"), Some((Level::Mid, Policy::Base)));
        assert_eq!(Level::Rated.name(), "rated");
        assert_eq!(Level::Mid.name(), "mid");
        assert_eq!(Level::Stock.name(), "stock");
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
                    controller: 1,
                    control: 0,
                    request: 12 << 23,
                },
                fault,
                reads: 0,
                writes: vec![],
                ran: false,
            }
        }
    }
    impl Io for Mock {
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

        fn issue(&mut self, word: Request) -> Result<()> {
            let request = word.word();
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
    }
    impl Mock {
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

    #[test]
    fn changing_recommendation_is_not_a_change_of_owner() {
        let sample = |hint| State::from_regs([0x00020819, hint, 0x06000000, 0x400], 1);
        let first = sample(0x19000700);
        let mut m = Mock::new(Fault::None);
        m.state = sample(0x19000800);
        let mut record = Record {
            level: Level::Mid,
            ..Default::default()
        };
        bounded(&mut m, first, &mut record, |b| {
            let request = b.state.request;
            b.state = State {
                request,
                ..sample(0x19000900)
            };
            Ok(())
        })
        .unwrap();
        assert_eq!(m.writes, [0x12000000, 0x06000000]);
        assert_eq!(record.restored, Some(0x06000000));
        for changed in [
            State {
                capability: 0x00020818,
                ..first
            },
            State {
                controller: 0,
                ..first
            },
            State {
                control: 0,
                ..first
            },
            State {
                request: 0,
                ..first
            },
        ] {
            let mut m = Mock::new(Fault::None);
            m.state = changed;
            assert_eq!(run(&mut m, first, Level::Mid), Err("changed"));
            assert!(m.writes.is_empty());
        }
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
        for capability in [0, 1, 4 << 16 | 26, 26 << 16 | 24, u32::MAX] {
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
}

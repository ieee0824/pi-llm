//! Optional CPU experiments. Never selected implicitly by a kernel,
//! model, prompt or GPU request. Zeroed Engine storage selects the old path.
#[derive(Clone, Copy, Default, Debug, PartialEq, Eq)]
pub(crate) struct Plan(u16);
pub(crate) const MIX: &[u8] = include_bytes!(concat!(env!("OUT_DIR"), "/mix-3b.bin"));

pub(crate) const DEP2: &[u8] = include_bytes!(concat!(env!("OUT_DIR"), "/mix-dep2.bin"));

impl Plan {
    const ACTIVE: u16 = 16;
    const MIXED: u16 = 8;
    const PIPE: u16 = 32;
    const DECL: u16 = 64;
    const SECOND: u16 = 128;
    const BATCH: u16 = 256;
    const QUICK: u16 = 512;
    const CORES: u16 = 1024;
    const SIBLING: u16 = 2048;

    pub(crate) fn parse(s: &str, has_mix: bool) -> Option<Self> {
        if s == "off" {
            return Some(Self::default());
        }
        let mut features = s.split('+');
        let base = features.next()?;
        let (core, mixed) = match base.strip_suffix("-mix") {
            Some(k) if has_mix => (k, Self::MIXED),
            Some(_) => return None,
            None => (base, 0),
        };
        let bits = match core {
            "plain" => 0,
            "head" => 1,
            "input" => 2,
            "rank" => 4,
            "head-input" => 3,
            "head-rank" => 5,
            "input-rank" => 6,
            "all" => 7,
            _ => return None,
        };
        let mut plan = Self::ACTIVE | bits | mixed;
        for feature in features {
            let bit = match feature {
                "tx" => Self::PIPE,
                "decl" => Self::DECL,
                "second" if mixed != 0 && !DEP2.is_empty() => Self::SECOND,
                "batch" => Self::BATCH,
                "quick" => Self::QUICK,
                "cores" if plan & Self::SIBLING == 0 => Self::CORES,
                "sibling" if plan & Self::CORES == 0 => Self::SIBLING,
                _ => return None,
            };
            if plan & bit != 0 {
                return None;
            }
            plan |= bit;
        }
        Some(Self(plan))
    }

    pub(crate) fn enabled(self) -> bool {
        self.0 != 0
    }
    pub(crate) fn head(self) -> bool {
        self.0 & 1 != 0
    }
    pub(crate) fn input(self) -> bool {
        self.0 & 2 != 0
    }
    pub(crate) fn rank(self) -> bool {
        self.0 & 4 != 0
    }
    pub(crate) fn mixed(self) -> bool {
        self.0 & Self::MIXED != 0
    }
    pub(crate) fn pipelined(self) -> bool {
        self.0 & Self::PIPE != 0
    }
    pub(crate) fn declaration(self) -> bool {
        self.0 & Self::DECL != 0
    }
    pub(crate) fn second(self) -> bool {
        self.0 & Self::SECOND != 0
    }
    pub(crate) fn batch(self) -> bool {
        self.0 & Self::BATCH != 0
    }
    pub(crate) fn quick(self) -> bool {
        self.0 & Self::QUICK != 0
    }
    /// None runs the original serial GQA. A true value selects the
    /// BSP's own SMT sibling for the contention control.
    pub(crate) fn gqa(self) -> Option<bool> {
        (self.0 & (Self::CORES | Self::SIBLING) != 0).then_some(self.0 & Self::SIBLING != 0)
    }
    pub(crate) fn bits(self) -> u16 {
        self.0
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn auxiliary_modes_are_explicit_and_reset() {
        assert!(!Plan::default().enabled());
        assert_eq!(Plan::parse("plain", false).unwrap().bits(), 16);
        let p = Plan::parse("head-rank-mix", true).unwrap();
        assert!(p.enabled() && p.head() && p.rank() && p.mixed() && !p.input());
        assert_eq!(Plan::default().gqa(), None);
        assert_eq!(
            Plan::parse("plain+cores", false).unwrap().gqa(),
            Some(false)
        );
        assert_eq!(
            Plan::parse("plain+sibling", false).unwrap().gqa(),
            Some(true)
        );
        let raw = Plan::parse("head-rank+tx+quick+batch", false).unwrap();
        assert!(raw.head() && raw.rank() && raw.pipelined() && raw.quick() && raw.batch());
        assert!(!raw.mixed() && !raw.second());
        assert_eq!(Plan::parse("plain+tx", false).unwrap().bits(), 48);
        let combo = Plan::parse("rank-mix+decl+tx+batch", true).unwrap();
        assert!(combo.rank() && combo.pipelined() && combo.declaration() && combo.batch());
        assert!(!combo.second() && combo.mixed());
        assert_eq!(
            Plan::parse("plain-mix+second", true).is_some(),
            !DEP2.is_empty()
        );
        for name in [
            "off+tx",
            "plain+batch+batch",
            "plain+cores+sibling",
            "plain+sibling+cores",
            "plain+cores+cores",
            "rank+",
            "head+second",
            "plain+tx+unknown",
            "off-mix",
            "all-mix-mix",
            " rank",
            "input-head",
            "head ",
            "plain-mix",
        ] {
            assert!(Plan::parse(name, false).is_none());
        }
        let mut e = crate::Engine::new().unwrap();
        assert!(!e.aux("head"));
        e.port(Some(crate::panel::Port::Znext));
        assert!(e.aux("head"));
        assert_eq!(e.aux("plain-mix"), !MIX.is_empty());
        assert!(e.aux("off"));
        assert!(!e.aux.enabled());
        assert!(e.aux("rank"));
        assert!(e.draft_for("1 40 prefer", crate::model::Format::QW41Coder3));
        assert!(!e.aux.enabled());
        assert!(e.aux("input"));
        e.port(None);
        assert!(!e.aux.enabled());
    }
}

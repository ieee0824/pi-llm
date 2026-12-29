//! A warm submission needs an exact receipt from this instance, plus fresh
//! observations before touching the GGTT and before ringing the doorbell.
//! The default diagnostic still accepts the measured cold state only.
use super::*;

#[derive(Clone, Copy, Debug, Default)]
pub(in crate::igpu) struct Idle {
    #[cfg(feature = "native-session")]
    last: Option<Receipt>,
}

#[cfg(feature = "native-session")]
#[derive(Clone, Copy, Debug)]
struct Receipt {
    id: u8,
    // One strip allocation per diagnostic id. Generation can submit a
    // freshly restored context to the same, still-owned allocation.
    serial: u16,
    tail: u32,
    csb: u32,
    status_hi: u32,
    ccid: u32,
}

#[cfg(feature = "native-session")]
impl Receipt {
    // TGL PRM 2c pp.893–895: ELS[63:32] is the *current* context,
    // [26:12] describes the *last* switch. After forcewake release the
    // NUC returned all five live fields to zero while retaining the
    // previous completion. No per-field wildcards or mixed snapshots.
    fn context(self, v: [u32; 5]) -> bool {
        v == [0; 5]
            || v == [
                self.tail,
                self.tail,
                Window(STRIP).page(COMMANDS),
                0x3000,
                self.status_hi,
            ]
    }
}

impl Idle {
    pub(in crate::igpu) fn snapshot(self, s: &Snapshot) -> Result<()> {
        #[cfg(feature = "native-session")]
        if let Some(p) = self.last {
            let v = s.samples;
            if s.active != [1, 1]
                || v[0] != 0
                || v[1] != 7
                || !p.context([v[2], v[3], v[4], v[5], v[9]])
                || v[6..9] != [0, 0x200, self.status()]
                || v[10..12] != [0, p.csb]
                || v[12] == v[13]
                || v[14] != v[3]
            {
                return Err("session-state-changed");
            }
            return Ok(());
        }
        idle(s)
    }

    pub(super) fn csb(self) -> u32 {
        #[cfg(feature = "native-session")]
        if let Some(p) = self.last {
            return p.csb;
        }
        0x7007
    }

    pub(super) fn status(self) -> u32 {
        #[cfg(feature = "native-session")]
        if self.last.is_some() {
            // No active element, Active to Idle and Context Complete.
            return 0x18001;
        }
        1
    }

    pub(super) fn descriptor(self, image: &Image) -> u64 {
        #[cfg(feature = "native-session")]
        if let Some(p) = self.last {
            // Gen12 SW ID [47:37]. Same GGTT address and tail, new LRCA
            // contents and root. Require a full ring restore (PRM 2d p.278).
            const FORCE_RESTORE: u64 = 1 << 2;
            return (image.descriptor() & !(0x7ff << 37))
                | ((1 + u64::from(p.serial)) << 37)
                | FORCE_RESTORE;
        }
        image.descriptor()
    }

    pub(in crate::igpu) fn check(self, bus: &mut impl Bus) -> Result<()> {
        #[cfg(feature = "native-session")]
        if let Some(p) = self.last {
            for (reg, expected) in [
                (STATUS, self.status()),
                (MI, 0x200),
                (CSB, p.csb),
                (0x229c, 0),
                (HWS, 0),
                (FAULT, 0),
            ] {
                if bus.reg(reg)? != expected {
                    return Err("session-register");
                }
            }
            let live = [
                bus.reg(0x2030)?,
                bus.reg(0x2034)?,
                bus.reg(0x2038)?,
                bus.reg(0x203c)?,
                bus.reg(STATUS + 4)?,
            ];
            let ccid = bus.reg(0x2180)?;
            if !p.context(live)
                || ccid & 1 != 0
                || (ccid != p.ccid && !(live == [0; 5] && ccid == 0))
            {
                return Err("session-context");
            }
            for i in 0..16 {
                if bus.reg(SQ + 4 * i)? != 0 {
                    return Err("submission-occupied");
                }
            }
            return Ok(());
        }
        ensure_empty(bus, &mut Survey::default())
    }

    #[cfg(feature = "native-session")]
    pub(in crate::igpu) fn count(self) -> u8 {
        self.last.map_or(0, |p| p.id)
    }
    #[cfg(feature = "native-session")]
    pub(in crate::igpu) const LIMIT: u8 = 24;

    #[cfg(feature = "native-session")]
    pub(in crate::igpu) fn request(self, cmd: &str) -> Result<u32> {
        let Some((number, mode)) = cmd
            .strip_prefix("IGPU NEXT ")
            .and_then(|s| s.split_once(' '))
        else {
            return Err("session-command");
        };
        if self.count() == 0
            || self.count() >= Self::LIMIT
            || number.starts_with(['0', '+'])
            || number.parse::<u8>() != Ok(self.count() + 1)
        {
            return Err("session-order");
        }
        match mode {
            "base" => Ok(336),
            "low" => Ok(64),
            "one" => Ok(112),
            "two" => Ok(224),
            #[cfg(feature = "native-stream")]
            s if head::weights::Policy::named(s).is_some() => Ok(336),
            #[cfg(feature = "native-rated")]
            s if rated::Level::select(s).is_some() => Ok(match s {
                "ratedlow" => 64,
                "ratedone" => 112,
                #[cfg(feature = "native-share")]
                "ratedboth112" => 112,
                "ratedtwo" => 224,
                _ => 336,
            }),
            _ => Err("session-mode"),
        }
    }

    /// Caller must also verify all output bits, original pixels, mappings,
    /// guard areas, power acknowledgements and the command image.
    #[cfg(feature = "native-session")]
    pub(in crate::igpu) fn completed(r: &Trial, expected_tail: u32) -> Result<Self> {
        let id = r.previous.count() + 1;
        Self::receipt(r, expected_tail, id, u16::from(id))
    }
    #[cfg(feature = "native-generate")]
    pub(in crate::igpu) fn serial(self) -> u16 {
        self.last.map_or(0, |p| p.serial)
    }
    #[cfg(feature = "native-generate")]
    pub(in crate::igpu) fn generated(r: &Trial, expected_tail: u32) -> Result<Self> {
        let prior = r.previous;
        if prior.count() != 1 || prior.serial() == 0 || prior.serial() >= 0x7ff {
            return Err("four-limit");
        }
        Self::receipt(r, expected_tail, 1, prior.serial() + 1)
    }
    #[cfg(feature = "native-session")]
    fn receipt(r: &Trial, expected_tail: u32, id: u8, serial: u16) -> Result<Self> {
        if id > Self::LIMIT
            || !r.touched
            || !r.submitted
            || !r.drained
            || r.pinned
            || r.bound != PAGES
            || r.detached != PAGES
            || r.fault != 0
            || r.status != 0x18001
            || r.mi != 0x200
            || (r.status_hi != 0 && r.status_hi != u32::from(serial) << 5)
            || r.csb == r.previous.csb()
            || r.csb == u32::MAX
            || r.start != Window(STRIP).page(COMMANDS)
            || r.ctl != 0x3000
            || r.head != expected_tail
            || r.tail != expected_tail
            || r.ccid & 1 != 0
            || r.tags != [stream::TAG; 3]
            || r.times.is_none()
        {
            return Err("session-incomplete");
        }
        Ok(Self {
            last: Some(Receipt {
                id,
                serial,
                tail: r.tail,
                csb: r.csb,
                status_hi: r.status_hi,
                ccid: r.ccid,
            }),
        })
    }
}

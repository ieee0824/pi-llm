//! Tiger Lake LP only. Firmware transport lives in efi.rs. The caller can
//! select a bounded test, never an address, mask or command stream.
#[cfg(target_os = "uefi")]
mod efi;
#[cfg(target_os = "uefi")]
pub use efi::report;
#[cfg(all(target_os = "uefi", feature = "native-generate"))]
pub(crate) use efi::Four;
#[cfg(all(target_os = "uefi", feature = "native-session"))]
pub use efi::{can_resume, Lab};
#[cfg(feature = "native-eu")]
pub const TILE_BYTES: usize = 28672;
#[cfg(feature = "native-head")]
pub const HEAD_BYTES: usize = 194_510_848;
#[cfg(all(feature = "native-eu", target_os = "uefi"))]
pub use efi::tile_ready;

#[cfg(any(test, target_os = "uefi"))]
mod control {
    pub(super) type Result<T> = core::result::Result<T, &'static str>;
    pub(super) const TGL: u32 = 0x9a78_8086;
    pub(super) const BAR_SIZE: u64 = 16 << 20;
    pub(super) const GT_ACK: u64 = 0x130044;
    pub(super) const RENDER_ACK: u64 = 0xd84;
    pub(super) const CORE: u64 = 0x138060;

    #[derive(Clone, Copy, PartialEq, Eq, Debug)]
    pub(super) enum Domain {
        Gt,
        Render,
    }
    impl Domain {
        pub(super) fn request(self) -> u64 {
            match self {
                Self::Gt => 0xa188,
                Self::Render => 0xa278,
            }
        }
        fn ack(self) -> u64 {
            match self {
                Self::Gt => GT_ACK,
                Self::Render => RENDER_ACK,
            }
        }
    }

    // EFI_PCI_IO_PROTOCOL_MEM only, BAR 0. See Intel i915 intel_uncore.c,
    // __gen12_fw_ranges and fw_domains_get_normal. No fallback bit or reset.
    pub(super) trait Device {
        fn read(&mut self, offset: u64) -> Result<u32>;
        fn request(&mut self, domain: Domain, acquire: bool) -> Result<()>;
        fn delay(&mut self);
    }

    #[derive(Default, Clone, Copy)]
    pub(super) struct Config {
        pub id: u32,
        pub class: u32,
        pub command: u32,
        pub pm: u32,
        pub bar: u64,
        pub base: u64,
        pub size: u64,
    }

    impl Config {
        pub fn validate(&self) -> Result<()> {
            if self.id != TGL || self.class >> 8 != 0x030000 {
                return Err("not-tgl");
            }
            if self.command & 2 == 0 {
                return Err("mem-disabled");
            }
            if self.pm & 3 != 0 || self.pm == u32::MAX {
                return Err("not-d0");
            }
            // Non-prefetchable 64-bit memory BAR. No write to determine its size.
            if self.bar & 15 != 4
                || self.bar & !15 != self.base
                || self.size != BAR_SIZE
                || self.base < BAR_SIZE
                || self.base & (BAR_SIZE - 1) != 0
                || self.base.checked_add(self.size).is_none()
            {
                return Err("bar0");
            }
            Ok(())
        }
    }

    pub(super) const SAMPLES: [(&str, u64); 15] = [
        ("eu", 0x9134),
        ("dss", 0x913c),
        ("tail", 0x2030),
        ("head", 0x2034),
        ("start", 0x2038),
        ("ctl", 0x203c),
        ("hws", 0x2080),
        ("mi", 0x209c),
        ("els_lo", 0x2234),
        ("els_hi", 0x2238),
        ("mode", 0x229c),
        ("csb", 0x23a0),
        ("t0", 0x2358),
        ("t1", 0x2358),
        ("head2", 0x2034),
    ];

    #[derive(Default)]
    pub(super) struct Snapshot {
        pub before: [u32; 2],
        pub active: [u32; 2],
        pub after: [u32; 2],
        pub core: u32,
        pub samples: [u32; SAMPLES.len()],
        pub attempted: bool,
    }
    fn acks(hw: &mut impl Device) -> Result<[u32; 2]> {
        let pair = [hw.read(GT_ACK)?, hw.read(RENDER_ACK)?];
        if pair.contains(&u32::MAX) {
            return Err("unreadable-ack");
        }
        Ok(pair)
    }
    fn wait(hw: &mut impl Device, domain: Domain, on: bool) -> Result<()> {
        for _ in 0..500 {
            let status = hw.read(domain.ack())?;
            if status == u32::MAX {
                return Err("unreadable-ack");
            }
            if (status & 1 != 0) == on {
                return Ok(());
            }
            hw.delay();
        }
        Err(if on {
            "acquire-timeout"
        } else {
            "release-timeout"
        })
    }

    fn release(hw: &mut impl Device, domain: Domain) -> Result<()> {
        hw.request(domain, false)?;
        wait(hw, domain, false)
    }

    pub(super) fn measure(
        hw: &mut impl Device,
        cfg: &Config,
        wake: bool,
        out: &mut Snapshot,
    ) -> Result<()> {
        while_awake(hw, cfg, wake, out, |_, _| Ok(()))
    }
    pub(super) fn while_awake<D: Device>(
        hw: &mut D,
        cfg: &Config,
        wake: bool,
        out: &mut Snapshot,
        run: impl FnOnce(&mut D, &Snapshot) -> Result<()>,
    ) -> Result<()> {
        cfg.validate()?;
        out.before = acks(hw)?;
        out.core = hw.read(CORE)?;
        if out.core == u32::MAX {
            return Err("core-status");
        }
        if !wake {
            return Ok(());
        }
        if out.before != [0, 0] || acks(hw)? != out.before {
            return Err("busy");
        }

        // No allocation, printing, callbacks to the network or early return
        // from the outer function until both requested bits have been released.
        out.attempted = true;
        let mut render = false;
        let sample = (|| -> Result<()> {
            hw.request(Domain::Gt, true)?;
            wait(hw, Domain::Gt, true)?;
            if acks(hw)? != [1, 0] {
                return Err("changed");
            }
            render = true;
            hw.request(Domain::Render, true)?;
            wait(hw, Domain::Render, true)?;
            out.active = acks(hw)?;
            if out.active != [1, 1] {
                return Err("not-awake");
            }
            for (dst, (_, reg)) in out.samples.iter_mut().zip(SAMPLES) {
                *dst = hw.read(reg)?;
                if *dst == u32::MAX {
                    return Err("invalid-register");
                }
                if reg == 0x2358 {
                    hw.delay();
                }
            }
            run(hw, out)
        })();
        // An error returned by a posted write does not imply that it did not
        // reach the device. Attempt both releases, even if the first fails.
        let r = if render {
            release(hw, Domain::Render)
        } else {
            Ok(())
        };
        let g = release(hw, Domain::Gt);
        out.after = acks(hw).map_err(|_| "ack-read")?;
        if r.is_err() || g.is_err() || out.after != out.before {
            return Err("restore");
        }
        sample
    }
}
#[cfg(all(feature = "native-ring", any(target_os = "uefi", test)))]
mod ring;
#[cfg(all(feature = "native-ring", target_os = "uefi"))]
pub use efi::{finished, power_off_only};
pub mod stream;
#[cfg(test)]
mod tests;

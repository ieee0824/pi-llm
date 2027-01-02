//! Controls for the existing guarded Twin decode and the tiled value pass.
#[cfg(test)]
use super::Result;
use super::{ticks, Run};
use core::{cell::Cell, fmt};

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Tuning {
    pv: u8,
    q8: [u8; 6],
    dot: u8,
}

impl Default for Tuning {
    fn default() -> Self {
        Self {
            pv: 2,
            q8: [0; 6],
            dot: 0,
        }
    }
}

impl Tuning {
    pub fn parse(s: &str) -> Option<Self> {
        let [pv @ b'0'..=b'2', b' ', modes @ ..] = s.as_bytes() else {
            return None;
        };
        if !matches!(modes.len(), 1 | 6) || !modes.iter().all(|m| (b'0'..=b'7').contains(m)) {
            return None;
        }
        Some(Self {
            pv: *pv - b'0',
            q8: core::array::from_fn(|i| modes[i % modes.len()] - b'0'),
            dot: 0,
        })
    }

    // Selecting OPT explicitly always restores its original arithmetic.
    // Only a subsequent DOT may opt into an alternative under plan 7.
    pub fn with_dot(self, s: &str) -> Option<Self> {
        let [n @ b'0'..=b'4'] = s.as_bytes() else {
            return None;
        };
        let dot = *n - b'0';
        (dot == 0 || self.q8[..3].contains(&7)).then_some(Self { dot, ..self })
    }

    pub fn dot(self) -> u8 {
        self.dot
    }

    pub fn span_probe(self) -> bool {
        self.q8[2] == 7
    }
}

impl fmt::Display for Tuning {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{} ", self.pv)?;
        let count = if self.q8.iter().all(|&m| m == self.q8[0]) {
            1
        } else {
            6
        };
        for m in &self.q8[..count] {
            write!(f, "{m}")?;
        }
        Ok(())
    }
}

impl Run {
    pub(in crate::qwen4) fn q8_probe_enabled(&self) -> bool {
        self.tuning.q8 != [0; 6]
    }

    pub fn tune(&mut self, config: Tuning) {
        self.tuning = config;
    }

    #[cfg(test)]
    pub(in crate::qwen4) fn set_opt(&mut self, pv: u8, q8: u8) -> Result<()> {
        if pv > 2 || q8 > 7 {
            return Err("Q4 opt");
        }
        self.tune(Tuning {
            pv,
            q8: [q8; 6],
            dot: 0,
        });
        Ok(())
    }

    pub(in crate::qwen4) fn pv(&self) -> u8 {
        if self.qsa() == 0 {
            0
        } else {
            self.tuning.pv
        }
    }

    #[cfg(target_arch = "x86_64")]
    pub(in crate::qwen4) fn q8_choice(&self, family: usize) -> u8 {
        // An explicit legacy plan, layout or stride always wins.
        if self.stride().is_none() && !self.line_q8() && self.q8_kernel() == super::Q8Kernel::Twin {
            self.tuning.q8[family]
        } else {
            0
        }
    }

    pub(in crate::qwen4) fn record_pv(&self, total_tiles: usize, live_tiles: usize) {
        for (counter, n) in self.opt_profile[6..].iter().zip([total_tiles, live_tiles]) {
            counter.set(counter.get() + n as u64);
        }
    }

    /// Sample only once. The family partition and total use the same TSC delta.
    pub(in crate::qwen4) fn record_q8(&self, family: usize, start: u64) {
        let delta = ticks().wrapping_sub(start);
        for counter in [&self.profile[1], &self.opt_profile[family]] {
            counter.set(counter.get().wrapping_add(delta));
        }
    }

    pub fn opt_cost(&self) -> [u64; 8] {
        self.opt_profile.each_ref().map(Cell::get)
    }

    pub(in crate::qwen4) fn dot(&self) -> u8 {
        self.tuning.dot()
    }

    #[cfg(target_arch = "x86_64")]
    pub(in crate::qwen4) fn record_dot(&self, rows: usize, blocks: [u32; 3]) {
        for (count, n) in self.dot_profile.iter().zip(blocks) {
            count.set(count.get() + rows as u64 * u64::from(n));
        }
    }

    pub fn dot_counts(&self) -> [u64; 3] {
        self.dot_profile.each_ref().map(Cell::get)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::string::ToString;

    #[test]
    fn protocol() {
        for p in 0..=2 {
            for m in 0..=7 {
                let cmd = alloc::format!("{p} {m}");
                assert_eq!(Tuning::parse(&cmd).unwrap().to_string(), cmd);
            }
        }
        for invalid in [
            "",
            "2 08",
            "2 8",
            "2 +1",
            "2  1",
            "3 0",
            "2 001820",
            "1 0000000",
            "1 0 ",
            "２ 0",
        ] {
            assert_eq!(Tuning::parse(invalid), None);
        }
        assert_eq!(Tuning::parse("2 777777").unwrap().to_string(), "2 7");
        assert_eq!(Tuning::parse("1 723056").unwrap().to_string(), "1 723056");
    }

    #[test]
    fn only_span_can_opt_into_joint_dots() {
        let base = Tuning::parse("2 770000").unwrap();
        for n in 0..=4 {
            let config = base.with_dot(&n.to_string()).unwrap();
            assert_eq!(config.dot(), n);
            assert_eq!(config.with_dot("0"), Some(base));
            assert_eq!(Tuning::parse(&config.to_string()), Some(base));
        }
        for s in ["", "5", "01", "+1", " 2", "3 ", "１"] {
            assert!(base.with_dot(s).is_none());
        }
        assert!(Tuning::parse("2 000777").unwrap().with_dot("1").is_none());
        assert!(Tuning::default().with_dot("1").is_none());
    }

    #[test]
    fn counters_and_control() {
        let mut run = Run::new("tvfast", 4, false).unwrap();
        run.tune(Tuning::parse("2 723605").unwrap());
        #[cfg(target_arch = "x86_64")]
        assert_eq!(
            core::array::from_fn(|i| run.q8_choice(i)),
            [7, 2, 3, 6, 0, 5]
        );
        run.set_qsa(0).unwrap();
        assert_eq!(run.pv(), 0);
        run.record_pv(5, 3);
        run.record_q8(2, u64::MAX - 8);
        assert_eq!(run.opt_cost(), [0, 0, 9, 0, 0, 0, 5, 3]);
        assert_eq!(run.q8_cost()[1], 9);
    }
}

//! Prompt-only experiments. The deployed four-position schedule and
//! synchronous progress are the control. Never change speculative widths.
use super::Run;
use core::fmt;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct InputPlan {
    width: usize,
    flags: u8,
}

impl Default for InputPlan {
    fn default() -> Self {
        Self { width: 4, flags: 0 }
    }
}

impl InputPlan {
    pub fn parse(s: &str) -> Option<Self> {
        let (width, bits) = s.split_once(' ')?;
        let width = match width {
            "4" => 4,
            "8" => 8,
            "16" => 16,
            _ => return None,
        };
        if bits.len() > 3
            || (bits.len() > 1 && bits.starts_with('0'))
            || !bits.bytes().all(|b| b.is_ascii_digit())
        {
            return None;
        }
        let flags = bits.parse::<u8>().ok()?;
        (flags < 192).then_some(Self { width, flags })
    }

    pub fn width(self) -> usize {
        self.width
    }
    pub fn burst(self) -> bool {
        self.flags & 1 != 0
    }
    pub(in crate::qwen4) fn larger(self) -> bool {
        self.flags & 2 != 0
    }
    pub(in crate::qwen4) fn fuse(self) -> bool {
        self.flags & 4 != 0
    }
    #[cfg(target_arch = "x86_64")]
    pub(in crate::qwen4) fn exact(self) -> bool {
        self.flags & 8 != 0
    }
    // Only one of the two integer kernels can be active.
    pub(in crate::qwen4) fn packed_pair(self) -> Option<bool> {
        match self.flags >> 6 {
            1 => Some(false),
            2 => Some(true),
            _ => None,
        }
    }
    pub(in crate::qwen4) fn packed(self) -> bool {
        self.flags & 16 != 0
    }
    #[cfg(target_arch = "x86_64")]
    pub(in crate::qwen4) fn offsets(self) -> bool {
        self.flags & 32 != 0
    }
}

impl fmt::Display for InputPlan {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{} {}", self.width, self.flags)
    }
}

impl Run {
    pub fn input_plan(&mut self, plan: InputPlan) {
        self.prompt = plan;
    }
    pub fn input_counts(&self) -> [usize; 3] {
        self.input_counts.get()
    }
    pub(in crate::qwen4) fn record_input(&self, which: usize, count: usize) {
        let mut counts = self.input_counts.get();
        counts[which] += count;
        self.input_counts.set(counts);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn explicit_width_and_canonical_flags_only() {
        for width in [4, 8, 16] {
            for flags in 0..192 {
                let s = alloc::format!("{width} {flags}");
                assert_eq!(alloc::format!("{}", InputPlan::parse(&s).unwrap()), s);
            }
        }
        assert_eq!(InputPlan::parse("4 0"), Some(InputPlan::default()));
        for invalid in [
            "8", "4 ", " 4 2", "8 3 ", "4 01", "16 +4", "8 192", "8 256", "32 1", "8 -1", "08 1",
        ] {
            assert!(InputPlan::parse(invalid).is_none());
        }
    }
}

//! Variants of kp-tvfast. Retain the original storage and four CPUs.
//! Only single-position work gets a larger budget. Batched kernels already
//! multiply the arithmetic per byte by the number of positions.
use super::{Lane, Relaxed, Run};

/// Only single-position Q8 panels in the original eight-row layout.
#[derive(Clone, Copy, Debug, PartialEq)]
pub(in crate::qwen4) enum Stride {
    Three,
    Four,
    Seed,
    Page,
}

#[derive(Default, Copy, Clone, Debug, PartialEq)]
pub(super) struct Decode {
    pub(super) zmm: bool,
    scale: usize,
    hc: bool,
    // None keeps the original GGUF access. Some(false) uses dword
    // products and Some(true) uses word pairs on the same packed bytes.
    stream: Option<bool>,
    router: bool,
    fp64: Option<bool>,
    line: bool,
    arith: bool,
    nt: bool,
    stride: Option<Stride>,
}

impl Decode {
    pub(super) fn parse(name: &str) -> Option<Self> {
        // Delivery is a BSP-only policy. Keep the arithmetic on every
        // lane exactly the same as the named synchronous control.
        let emit = name.strip_prefix("tx-");
        let name = emit.unwrap_or(name);
        let (name, stride) = match name.split_once('-') {
            Some(("q3", rest)) => (rest, Some(Stride::Three)),
            Some(("q4", rest)) => (rest, Some(Stride::Four)),
            Some(("qs", rest)) => (rest, Some(Stride::Seed)),
            Some(("qp", rest)) => (rest, Some(Stride::Page)),
            _ => (name, None),
        };
        let nt = name.starts_with("nt-");
        let name = name.strip_prefix("nt-").unwrap_or(name);
        let (name, line, arith) = match name.split_once('-') {
            Some(("co", rest)) => (rest, true, false),
            Some(("ar", rest)) => (rest, false, true),
            Some(("car", rest)) => (rest, true, true),
            _ => (name, false, false),
        };
        let (name, fp64) = match name.split_once('-') {
            Some(("fc", rest)) => (rest, Some(false)),
            Some(("bc", rest)) => (rest, Some(true)),
            _ => (name, None),
        };
        if emit.is_some() && (fp64.is_none() || name != "du16-tvfast") {
            return None;
        }
        let single_layout = fp64.is_none() && matches!(name, "d16-tvfast" | "w16-tvfast");
        if stride.is_some() && line {
            return None;
        }
        if (fp64.is_some() || line || arith || nt || stride.is_some())
            && !single_layout
            && !matches!(
                name,
                "x-tvfast" | "u16-tvfast" | "du16-tvfast" | "wu16-tvfast"
            )
        {
            return None;
        }
        let (zmm, scale, hc) = match name {
            "z-tvfast" => (true, 1, false),
            "b-tvfast" => (false, 4, false),
            "zb-tvfast" => (true, 4, false),
            "h-tvfast" => (false, 1, true),
            "bh-tvfast" => (false, 4, true),
            "zh-tvfast" => (true, 1, true),
            "x2-tvfast" => (true, 2, true),
            "x-tvfast" => (true, 4, true),
            "d16-tvfast" | "w16-tvfast" | "u16-tvfast" | "du16-tvfast" | "wu16-tvfast" => {
                (true, 4, true)
            }
            _ => return None,
        };
        let stream = match name {
            "d16-tvfast" | "du16-tvfast" => Some(false),
            "w16-tvfast" | "wu16-tvfast" => Some(true),
            _ => None,
        };
        let router = matches!(name, "u16-tvfast" | "du16-tvfast" | "wu16-tvfast");
        Some(Self {
            zmm,
            scale,
            hc,
            stream,
            router,
            fp64,
            line,
            arith,
            nt,
            stride,
        })
    }
}

// AVX-512BW is not implied by the ordinary F/VL/VNNI feature test.
// Check it on every logical CPU before publishing a job.
pub(super) fn bw() -> bool {
    #[cfg(target_arch = "x86_64")]
    {
        core::arch::x86_64::__cpuid_count(7, 0).ebx & (1 << 30) != 0
    }
    #[cfg(not(target_arch = "x86_64"))]
    {
        false
    }
}

impl Run {
    pub fn overlap_delivery(name: &str) -> bool {
        name.starts_with("tx-") && Self::decode_name(name)
    }

    pub(in crate::qwen4) fn stride(&self) -> Option<Stride> {
        self.lanes[0].decode.stride
    }
    pub fn line_name(name: &str) -> bool {
        Decode::parse(name).is_some_and(|x| x.line)
    }
    pub fn enhanced_name(name: &str) -> bool {
        Decode::parse(name).is_some_and(|x| x.line || x.arith || x.nt || x.stride.is_some())
    }
    pub(in crate::qwen4) fn stream_gdn(&self) -> bool {
        self.lanes[0].decode.nt
    }
    pub(in crate::qwen4) fn line_q8(&self) -> bool {
        self.lanes[0].decode.line
    }
    pub(in crate::qwen4) fn arith(&self) -> bool {
        self.lanes[0].decode.arith
    }
    pub fn exact_name(name: &str) -> bool {
        Decode::parse(name).is_some_and(|v| v.fp64.is_some())
    }
    #[cfg(target_arch = "x86_64")]
    pub(in crate::qwen4) fn exact_dense(&self) -> Option<bool> {
        self.lanes[0].decode.fp64
    }
    pub fn stream_counts(&self) -> [usize; 4] {
        self.stream_counts.get()
    }
    pub(in crate::qwen4) fn record_stream(&self, slot: usize, n: usize) {
        let mut c = self.stream_counts.get();
        c[slot] += n;
        self.stream_counts.set(c);
    }
    pub fn stream_requirements(name: &str) -> (bool, bool) {
        let d = Decode::parse(name).unwrap_or_default();
        (d.router, d.stream.is_some())
    }
    pub(in crate::qwen4) fn stream_q4(&self) -> Option<bool> {
        self.lanes[0].decode.stream
    }
    pub(in crate::qwen4) fn router16(&self) -> bool {
        self.lanes[0].decode.router
    }
    pub fn decode_name(name: &str) -> bool {
        Decode::parse(name).is_some()
    }
    pub fn decode_supported(name: &str) -> bool {
        !Decode::parse(name).is_some_and(|v| v.zmm) || bw()
    }
    pub(in crate::qwen4) fn decode_hc(&self) -> bool {
        self.lanes[0].decode.hc
    }
    /// Optional upper bound including entry and exit. Audit only.
    pub fn monitor_guards(&mut self) {
        for l in &mut self.lanes {
            l.profile_guards = true;
        }
    }
    pub fn peak_guards(&self) -> [usize; 4] {
        self.lanes.each_ref().map(|l| l.peak.load(Relaxed))
    }
}

impl Lane {
    #[cfg(target_arch = "x86_64")]
    pub(in crate::qwen4) fn direct_q4(&self) -> bool {
        self.decode.zmm
    }
    pub(in crate::qwen4) fn single_rows(&self, stride: usize) -> usize {
        let scale = self.decode.scale.max(1);
        (scale * 128).min((scale * (128 << 10)) / stride)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn delivery_does_not_change_the_arithmetic_plan() {
        for flags in ["", "nt-ar-", "co-", "qp-", "qs-ar-", "q3-nt-", "q4-nt-ar-"] {
            for bf in ["fc", "bc"] {
                let old = alloc::format!("{flags}{bf}-du16-tvfast");
                let new = alloc::format!("tx-{old}");
                assert!(!Run::overlap_delivery(&old));
                assert!(Run::overlap_delivery(&new));
                assert_eq!(Decode::parse(&new), Decode::parse(&old));
                assert!(Run::valid(&new, 4));
                assert!(!Run::valid(&new, 2));
            }
        }
        for bad in ["x", "q3-co-fc-du16", "tx-fc-du16", "fc-u16", "du16", "kp"] {
            let name = alloc::format!("tx-{bad}-tvfast");
            assert!(!Run::overlap_delivery(&name));
            assert!(!Run::valid(&name, 4));
        }
    }

    #[test]
    fn stride_is_single_and_separate_from_contiguous_layout() {
        use super::{Decode, Stride};
        for (tag, value) in [
            ("q3", Stride::Three),
            ("q4", Stride::Four),
            ("qs", Stride::Seed),
            ("qp", Stride::Page),
        ] {
            for stem in ["x", "ar-bc-du16", "nt-fc-u16", "nt-ar-bc-wu16", "d16"] {
                let before = alloc::format!("{stem}-tvfast");
                let mut choice = Decode::parse(&alloc::format!("{tag}-{before}")).unwrap();
                assert_eq!(choice.stride.take(), Some(value));
                assert_eq!(Decode::parse(&before), Some(choice));
            }
            for bad in ["co-x", "nt-car-u16", "z", "kp", "q3-x", "bc-w16"] {
                assert!(Decode::parse(&alloc::format!("{tag}-{bad}-tvfast")).is_none());
            }
        }
    }
    #[test]
    fn bounded_and_opt_in() {
        for name in [
            "z-tvfast",
            "b-tvfast",
            "zb-tvfast",
            "h-tvfast",
            "bh-tvfast",
            "zh-tvfast",
            "x2-tvfast",
            "x-tvfast",
        ] {
            assert!(Run::valid(name, 4));
            assert!(Run::expert_name(name) && Run::packed_name(name));
            assert!(!Run::valid(name, 2));
            assert!(!Run::valid(name, 1));
            assert!(Run::new(name, 4, false).is_err());
            assert!(!Run::valid(&alloc::format!("j-{name}"), 4));
            let l = Lane {
                decode: Decode::parse(name).unwrap(),
                ..Lane::default()
            };
            for stride in [272, 288, 512, 544, 1152, 2176, 4352, 8704, 16384] {
                let n = l.single_rows(stride);
                assert!((8..=512).contains(&n));
                assert!(n * stride <= 512 * 1024);
            }
        }
        assert_eq!(Lane::default().single_rows(16384), 8);
        assert_eq!(Lane::default().single_rows(272), 128);
        assert!(!Run::decode_name("kp-tvfast"));
    }
}

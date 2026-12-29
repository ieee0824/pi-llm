//! Optional Coder 3B GQA kernels. Matrix scheduling and speculation are
//! independent of this choice. State belongs to one network and request.
use crate::CTX;
#[cfg(target_arch = "x86_64")]
mod kernels;
#[cfg(all(target_arch = "x86_64", any(test, target_os = "uefi")))]
mod micro;
#[cfg(any(test, target_os = "uefi"))]
mod paired;
#[cfg(all(target_arch = "x86_64", target_os = "uefi"))]
pub use micro::bench;
#[cfg(all(target_os = "uefi", target_arch = "x86_64"))]
pub fn pair_check(name: &str) -> Result<alloc::string::String, &'static str> {
    paired::run(name)
}

#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
#[repr(u8)]
enum Mode {
    #[default]
    Reference = 0, // the engine and networks are zero-initialized
    Sse,
    Zmm,
    Soft,
}

impl Mode {
    fn wide(self) -> bool {
        matches!(self, Self::Zmm | Self::Soft)
    }
}

#[derive(Clone, Copy, Debug, Default)]
pub(crate) struct State {
    mode: Mode,
    shadow: bool,
    groups: usize,
    keys: usize,
    restored: usize,
    checked: usize,
    pub(crate) failed: bool,
}

impl State {
    pub(crate) fn select(name: &str) -> Option<Self> {
        let (shadow, name) = name
            .strip_prefix("check-")
            .map_or((false, name), |n| (true, n));
        let mode = match name {
            "ref" if !shadow => Mode::Reference,
            "sse" if cfg!(target_arch = "x86_64") => Mode::Sse,
            "zmm" => Mode::Zmm,
            "soft" => Mode::Soft,
            _ => return None,
        };
        if mode.wide() && !wide_enabled() {
            return None;
        }
        Some(Self {
            mode,
            shadow,
            ..Self::default()
        })
    }

    pub(crate) fn enabled(&self) -> bool {
        self.mode != Mode::Reference
    }

    pub(crate) fn soft(&self) -> bool {
        self.mode == Mode::Soft
    }

    pub(crate) fn checking(&self) -> bool {
        self.shadow
    }

    pub(crate) fn report(&self) -> alloc::string::String {
        let name = match self.mode {
            Mode::Reference => "ref",
            Mode::Sse => "sse",
            Mode::Zmm => "zmm",
            Mode::Soft => "soft",
        };
        let prefix = if self.shadow { "check-" } else { "" };
        alloc::format!(
            "ATTNSTATS {prefix}{name} {} {} {} {} {}",
            self.groups,
            self.keys,
            self.restored,
            self.checked,
            u8::from(self.failed)
        )
    }

    pub(crate) fn compare<const H: usize>(&mut self, actual: &[[f32; H]], expected: &[[f32; H]]) {
        if actual.len() != expected.len()
            || !actual
                .as_flattened()
                .iter()
                .zip(expected.as_flattened())
                .all(|(x, y)| x.is_finite() && x.to_bits() == y.to_bits())
        {
            self.failed = true;
            return;
        }
        self.checked += actual.len() * H;
    }

    /// Adapt the three shared Qwen profiles without casting any slices.
    /// Fail closed if called with another shape or after a failed restore.
    pub(crate) fn apply<const H: usize, const R: usize>(
        &mut self,
        k: &[[u16; H]],
        v: &[[u16; H]],
        q: &[[f32; H]],
        y: &mut [[f32; H]],
        scores: &mut [[f32; CTX]; R],
    ) {
        if self.failed
            || H != 128
            || R != 8
            || q.len() != 8
            || y.len() != 8
            || !(1..=CTX).contains(&k.len())
            || k.len() != v.len()
            || !self.enabled()
        {
            self.failed = true;
            return;
        }
        #[cfg(target_arch = "x86_64")]
        {
            let k = k.as_flattened().as_chunks::<128>().0;
            let v = v.as_flattened().as_chunks::<128>().0;
            let q = q.as_flattened().as_chunks::<128>().0;
            let y = y.as_flattened_mut().as_chunks_mut::<128>().0;
            let scores: &mut kernels::Scores = scores.as_mut_slice().try_into().unwrap();
            if self.mode == Mode::Sse {
                kernels::sse(k, v, q, y, scores);
            } else {
                let soft = self.mode == Mode::Soft;
                // SAFETY: only the guarded path enters the target-feature code.
                if !crate::panel::with_wide_state(|| unsafe {
                    kernels::zmm(k, v, q, y, scores, soft);
                }) {
                    self.failed = true;
                    return;
                }
                self.restored += 1;
            }
            self.groups += 1;
            self.keys += k.len();
        }
        #[cfg(not(target_arch = "x86_64"))]
        {
            let _ = scores;
            self.failed = true;
        }
    }
}

fn wide_enabled() -> bool {
    #[cfg(target_arch = "x86_64")]
    {
        crate::panel::wide_available()
    }
    #[cfg(not(target_arch = "x86_64"))]
    {
        false
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::Engine;
    #[test]
    fn attention_is_opt_in_and_invalidates_previous_keys() {
        let mut engine = Engine::new().unwrap();
        assert_eq!(engine.attention_stats(), "ATTNSTATS ref 0 0 0 0 0");
        assert!(!engine.attention("ref"));
        engine.port(Some(crate::panel::Port::Stock));
        for bad in [
            "",
            "check-ref",
            "check-check-sse",
            "REF",
            "sse ",
            "soft\nQUIT",
        ] {
            assert!(!engine.attention(bad));
        }
        for name in ["zmm", "soft", "check-zmm", "check-soft"] {
            assert_eq!(engine.attention(name), wide_enabled());
        }
        engine.prefix.commit(1, 1, &[2, 3, 5]);
        assert!(engine.attention("ref"));
        assert_eq!(engine.prefix.begin(), 0);
        if cfg!(target_arch = "x86_64") {
            assert!(engine.attention("check-sse"));
            assert!(engine.attention.checking());
            engine.port(Some(crate::panel::Port::Stock));
            assert!(!engine.attention.enabled());
            assert!(engine.attention("sse"));
        }
        engine.port(None);
        assert!(!engine.attention.enabled() && !engine.attention("sse"));
    }

    #[test]
    fn mismatches_and_invalid_shapes_stay_failed() {
        let mut trial = State {
            mode: Mode::Sse,
            shadow: true,
            ..State::default()
        };
        trial.compare(&[[1., 0.]], &[[1., 0.]]);
        assert_eq!(trial.checked, 2);
        trial.compare(&[[1., 0.]], &[[1., -0.]]);
        assert!(trial.failed);
        let mut scores = [[0.; CTX]; 1];
        trial = State {
            mode: Mode::Sse,
            ..State::default()
        };
        trial.apply(
            &[[0; 4]],
            &[[0; 4]],
            &[[0.; 4]],
            &mut [[-1.; 4]],
            &mut scores,
        );
        assert!(trial.failed && trial.groups == 0);
        let mut attn = unsafe { crate::zeroed_box::<crate::coder3::net::Attn>() }.unwrap();
        attn.trial = trial;
        let mut out = [[1.; 128]; 8];
        attn.cpu_group(&[[0; 128]], &[[0; 128]], &[[0.; 128]; 8], &mut out);
        assert!(attn.trial.failed && out == [[1.; 128]; 8]);
    }

    #[cfg(target_arch = "x86_64")]
    #[test]
    fn same_group_path_as_decoder_reports_only_completed_checks() {
        let mut attn = unsafe { crate::zeroed_box::<crate::coder3::net::Attn>() }.unwrap();
        let mut out = [[1.; 128]; 8];
        attn.trial = State::select("check-sse").unwrap();
        attn.cpu_group(
            &[[0; 128]; 3],
            &[[0x3f80; 128]; 3],
            &[[0.; 128]; 8],
            &mut out,
        );
        assert_eq!(attn.trial.report(), "ATTNSTATS check-sse 1 3 0 1024 0");
        assert_eq!(out, [[1.; 128]; 8]);
    }
}

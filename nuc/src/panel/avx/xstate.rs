//! Standard (not compacted) XSAVE format. We never request PKRU, MPX,
//! other non-vector state. Extra AVX-512 components are enabled only for
//! explicit VNNI or wide attention after CPU-local capability checks.
pub(super) const SMALL: usize = 832;
pub(super) const LARGE: usize = 2688;
const YMM: u32 = 4;
const WIDE: u32 = 0xe0;
const SIZES: [usize; 4] = [256, 64, 512, 1024];
const BITS: [u32; 4] = [2, 5, 6, 7];

// Standard-layout subleaves only. No CPUID.0xd.0:EBX (dynamic).
pub(super) struct Layout([(u32, u32, u32); 4]);

impl Layout {
    pub fn read(get: impl FnMut(u32) -> (u32, u32, u32)) -> Self {
        Self(BITS.map(get))
    }

    pub fn plan(&self, old: u64, supported: u32) -> Option<Plan> {
        Plan::for_worker(old, supported, true, |bit| match bit {
            2 => self.0[0],
            5..=7 => self.0[bit as usize - 4],
            _ => (0, 0, 0),
        })
    }
}

#[derive(Clone, Copy, Debug)]
pub(super) struct Plan {
    pub active: u64,
    pub mask: u32,
    offsets: [usize; 4],
}

impl Plan {
    // Validate the original combination before enabling anything. In particular,
    // never turn an invalid partial set of AVX-512 components into a valid plan.
    pub fn for_worker(
        old: u64,
        supported: u32,
        vnni: bool,
        get: impl Fn(u32) -> (u32, u32, u32),
    ) -> Option<Self> {
        let basic = Self::new(old, supported, &get)?;
        if vnni && basic.mask == YMM {
            return Self::new(basic.active | u64::from(WIDE), supported, get);
        }
        Some(basic)
    }

    /// Accept only known architectural combinations. No component may
    /// overflow our buffer, overlap the legacy area or another component,
    /// or require supervisor-state instructions.
    pub fn new(old: u64, supported: u32, get: impl Fn(u32) -> (u32, u32, u32)) -> Option<Self> {
        // Components 3/4 and 9, where present, are left completely alone.
        if old & !0x2ff != 0
            || old & 1 == 0
            || old & 6 == 4
            || !matches!(old & 0x18, 0 | 0x18)
            || (old | 7) & !u64::from(supported) != 0
        {
            return None;
        }
        let wide = match (old as u32) & WIDE {
            0 => false,
            WIDE if old & 7 == 7 => true,
            _ => return None,
        };
        let mask = if wide { YMM | WIDE } else { YMM };
        let mut offsets = [0; 4];
        let mut end = 576;
        for i in 0..if wide { 4 } else { 1 } {
            let (length, start, flags) = get(BITS[i]);
            let start = start as usize;
            if flags & 1 != 0
                || length as usize != SIZES[i]
                || start < end
                || (i == 0 && start != 576)
                || start > LARGE - SIZES[i]
            {
                return None;
            }
            offsets[i] = start;
            end = start + SIZES[i];
        }
        Some(Self {
            active: old | 7,
            mask,
            offsets,
        })
    }

    pub fn size(self) -> usize {
        if self.mask == YMM {
            SMALL
        } else {
            LARGE
        }
    }

    pub fn same<const N: usize>(self, before: &Area<N>, after: &Area<N>) -> bool {
        if N != self.size() || before.0[24..28] != after.0[24..28] {
            return false;
        }
        for (i, &offset) in self.offsets.iter().enumerate() {
            if offset == 0 {
                break;
            }
            // XRSTOR initializes an unrepresented component. Its bytes
            // in the save area are not part of the architectural state.
            let present = |a: &Area<N>| a.0[512] & (1 << BITS[i]) != 0;
            let range = offset..offset + SIZES[i];
            let (a, b) = (&before.0[range.clone()], &after.0[range]);
            let equal = match (present(before), present(after)) {
                (true, true) => a == b,
                (false, false) => true,
                (false, true) => b.iter().all(|&x| x == 0),
                (true, false) => a.iter().all(|&x| x == 0),
            };
            if !equal {
                return false;
            }
        }
        true
    }
}

#[repr(C, align(64))]
pub(super) struct Area<const N: usize>(pub [u8; N]);

#[cfg(test)]
mod tests {
    use super::*;
    fn component(n: u32) -> (u32, u32, u32) {
        match n {
            2 => (256, 576, 0),
            5 => (64, 1088, 0),
            6 => (512, 1152, 0),
            7 => (1024, 1664, 0),
            _ => panic!(),
        }
    }
    #[test]
    fn vnni_preserves_prior_state_and_needs_the_entire_wide_image() {
        for old in [1, 3, 7, 0x207, 0xe7, 0x2e7, 0x2ff] {
            for wide in [false, true] {
                let p = Plan::for_worker(old, 0x2ff, wide, component).unwrap();
                assert_eq!(p.active, old | if wide { 0xe7 } else { 7 });
                assert_eq!(p.mask, if p.active & 0xe0 != 0 { 0xe4 } else { 4 });
            }
        }
        for (old, supported) in [(0, 0xe7), (0x47, 0xe7), (7, 7), (1, 0x67), (1, 0xa7)] {
            assert!(Plan::for_worker(old, supported, true, component).is_none());
        }
        assert!(Plan::for_worker(1, 0xe7, true, |i| if i == 7 {
            (1024, 1665, 0)
        } else {
            component(i)
        })
        .is_none());
    }
    #[test]
    fn local_layout_caches_no_enabled_bits() {
        let mut reads = 0;
        let layout = Layout::read(|bit| {
            reads += 1;
            component(bit)
        });
        for old in 0..=0x400 {
            for mask in [7, 0x67, 0xe7, 0x2ff] {
                let fields = |p: Plan| (p.mask, p.active, p.offsets);
                assert_eq!(
                    layout.plan(old, mask).map(fields),
                    Plan::for_worker(old, mask, true, component).map(fields)
                );
            }
        }
        assert_eq!(reads, 4);
        let invalid = Layout::read(|n| if n == 5 { (64, 700, 0) } else { component(n) });
        assert!(invalid.plan(1, 0xe7).is_none());
    }
    #[test]
    fn user_state_never_drops_enabled_bits() {
        for old in [
            1, 3, 7, 0x19, 0x1f, 0x201, 0x203, 0x207, 0x21f, 0xe7, 0xff, 0x2e7, 0x2ff,
        ] {
            let p = Plan::new(old, 0x2ff, component).unwrap();
            let wide = old & 0xe0 != 0;
            assert_eq!(p.active, old | 7);
            assert_eq!(p.mask, if wide { 0xe4 } else { 4 });
            assert_eq!(p.size(), if wide { LARGE } else { SMALL });
        }
        for old in [
            0,
            2,
            5,
            9,
            0x27,
            0x67,
            0xe1,
            0xe3,
            0x107,
            0x407,
            0x1_0000_0007,
        ] {
            assert!(Plan::new(old, u32::MAX, component).is_none());
        }
        assert!(Plan::new(1, 3, component).is_none());
        assert!(Plan::new(0xe7, 7, component).is_none());
        assert!(Plan::new(0x207, 7, component).is_none());
        for (bad, value) in [
            (2, (256, 575, 0)),
            (5, (64, 700, 0)),
            (6, (512, 1152, 1)),
            (6, (511, 1152, 0)),
            (7, (1024, 1665, 0)),
            (7, (1024, u32::MAX, 0)),
            (7, (1024, 1663, 0)),
        ] {
            assert!(
                Plan::new(0xe7, 0xe7, |n| if n == bad { value } else { component(n) }).is_none()
            );
        }
    }
    #[test]
    fn restore_compares_every_enabled_vector_component() {
        let narrow = Plan::new(1, 7, component).unwrap();
        let wide = Plan::new(0x2e7, 0x2e7, component).unwrap();
        let mut a = Area([0; LARGE]);
        let mut b = Area([0; LARGE]);
        assert!(!narrow.same(&a, &b));
        assert_eq!(core::mem::align_of::<Area<LARGE>>(), 64);
        for i in 0..4 {
            let bit = 1 << BITS[i];
            let last = wide.offsets[i] + SIZES[i] - 1;
            b.0[last] = 9;
            assert!(wide.same(&a, &b));
            b.0[512] = bit;
            assert!(!wide.same(&a, &b));
            assert!(!wide.same(&b, &a));
            a.0[512] = bit;
            assert!(!wide.same(&a, &b));
            a.0[last] = 9;
            assert!(wide.same(&a, &b));
            b.0[last] = 0;
            a.0[512] = 0;
            assert!(wide.same(&a, &b));
            b.0[512] = 0;
        }
        b.0[27] = 1;
        assert!(!wide.same(&a, &b));
        let a = Area([0; SMALL]);
        let mut b = Area([0; SMALL]);
        assert!(narrow.same(&a, &b));
        b.0[512] = 4;
        b.0[831] = 1;
        assert!(!narrow.same(&a, &b));
    }
}

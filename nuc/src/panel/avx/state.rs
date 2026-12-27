//! Per-AP AVX state for a blocking MP Services callback. No Boot Services,
//! allocations, BIOS writes, or changes on the boot processor in this module.
use super::{worker, Job, Vectors};
use core::{
    arch::{asm, x86_64::__cpuid_count},
    sync::atomic::Ordering,
};

const OSXSAVE: u64 = 1 << 18;
const IF: u64 = 1 << 9;
const OFFSET: usize = 576;
const LENGTH: usize = 256;

// Standard (not compacted) XSAVE, requesting only component 2. A fresh
// buffer has a zero header including XCOMP_BV and all reserved fields.
#[repr(C, align(64))]
struct Area([u8; OFFSET + LENGTH]);

#[inline(always)]
unsafe fn cr4() -> u64 {
    let value;
    unsafe { asm!("mov {}, cr4", out(reg) value, options(nostack, preserves_flags)) };
    value
}

#[inline(always)]
unsafe fn set_cr4(value: u64) {
    unsafe { asm!("mov cr4, {}", in(reg) value, options(nostack, preserves_flags)) }
}

#[inline(always)]
unsafe fn xcr0() -> u64 {
    let (lo, hi): (u32, u32);
    unsafe {
        asm!("xgetbv", in("ecx") 0u32, out("eax") lo, out("edx") hi, options(nostack, preserves_flags))
    }
    u64::from(lo) | (u64::from(hi) << 32)
}

#[inline(always)]
unsafe fn set_xcr0(value: u64) {
    unsafe {
        asm!("xsetbv", in("ecx") 0u32, in("eax") value as u32, in("edx") (value >> 32) as u32, options(nostack, preserves_flags))
    }
}

// The standard area also contains MXCSR. Save it explicitly because the
// low halves of the vector registers continue to follow the x64 EFI ABI.
#[inline(always)]
unsafe fn save(a: &mut Area) {
    unsafe {
        asm!("xsave64 [{area}]", "stmxcsr [{area} + 24]",
            area = in(reg) a.0.as_mut_ptr(), in("eax") 4u32, in("edx") 0u32,
            options(nostack, preserves_flags))
    }
}

#[inline(always)]
unsafe fn restore(a: &Area) {
    unsafe {
        asm!("xrstor64 [{area}]", "ldmxcsr [{area} + 24]",
            area = in(reg) a.0.as_ptr(), in("eax") 4u32, in("edx") 0u32,
            options(nostack, preserves_flags))
    }
}

impl Area {
    fn upper(&self) -> &[u8] {
        // XRSTOR initializes the component when XSTATE_BV[2] is clear.
        if self.0[512] & 4 == 0 {
            &[0u8; LENGTH]
        } else {
            &self.0[OFFSET..]
        }
    }
}

/// SAFETY: caller is the AP itself, in our UEFI application, with XSAVE,
/// XMM, YMM and AVX2 advertised by CPUID. No other caller may invoke this.
pub(super) unsafe fn execute(job: &Job<'_>, counts: &Vectors) -> bool {
    let component = __cpuid_count(0xd, 2);
    if component.ebx != OFFSET as u32 || component.eax != LENGTH as u32 {
        return false;
    }
    let (cs, cr0): (u16, u64);
    unsafe { asm!("mov {0:x}, cs", out(reg) cs, options(nostack, preserves_flags)) };
    if cs & 3 != 0 {
        return false;
    }
    unsafe { asm!("mov {}, cr0", out(reg) cr0, options(nostack, preserves_flags)) };
    let old_cr4 = unsafe { cr4() };
    if cr0 & 0xc != 0 || old_cr4 & (1 << 9) == 0 {
        return false; // TS, EM or no OSFXSR
    }
    let mut before = Area([0; OFFSET + LENGTH]);
    let mut after = Area([0; OFFSET + LENGTH]);
    let flags: u64;
    // SAFETY: privilege, CPUID and area bounds were checked above. Save
    // IF, cover only local work, and take a single path back to EFI. An
    // interrupt handler cannot see a partially restored register set.
    let mut ran = None;
    let mut ok = true;
    unsafe {
        asm!("pushfq", "pop {}", "cli", out(reg) flags);
        if old_cr4 & OSXSAVE == 0 {
            set_cr4(old_cr4 | OSXSAVE);
        }
        let old_xcr0 = xcr0();
        // Do not touch a wider active context (e.g. AVX-512). Its state
        // would need a larger XSAVE image. Bit 0 must always be enabled.
        if matches!(old_xcr0, 1 | 3 | 7) {
            if old_xcr0 != 7 {
                set_xcr0(7);
            }
            if xcr0() == 7 {
                save(&mut before);
                let rows = worker(job);
                restore(&before);
                save(&mut after);
                ok = before.upper() == after.upper() && before.0[24..28] == after.0[24..28];
                ran = Some((rows, old_xcr0 != 7 || old_cr4 & OSXSAVE == 0));
            }
            if old_xcr0 != 7 {
                set_xcr0(old_xcr0);
            }
            ok &= xcr0() == old_xcr0;
        }
        if old_cr4 & OSXSAVE == 0 {
            set_cr4(old_cr4);
        }
        ok &= cr4() == old_cr4;
        if flags & IF != 0 {
            asm!("sti", options(nostack));
        }
    }
    let Some((rows, changed)) = ran else {
        return false;
    };
    counts.entered.fetch_add(1, Ordering::Relaxed);
    if changed {
        counts.changed.fetch_add(1, Ordering::Relaxed);
    }
    if ok {
        counts.restored.fetch_add(1, Ordering::Relaxed);
    } else {
        counts.broken.store(true, Ordering::Release);
    }
    counts.rows.fetch_add(rows, Ordering::Relaxed);
    true
}

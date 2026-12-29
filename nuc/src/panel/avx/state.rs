//! CPU-local AVX state. No Boot Services, allocation, synchronization waits
//! or BIOS writes in the interrupt-masked region. The four-way pool and the
//! single-worker microbenchmark use bounded slices on the BSP.
use super::{
    worker,
    xstate::{Area, Layout, Plan, LARGE, SMALL},
    Job, Vectors,
};
use core::{
    arch::{asm, x86_64::__cpuid_count},
    sync::atomic::Ordering,
};

const OSXSAVE: u64 = 1 << 18;
const IF: u64 = 1 << 9;
const OSFXSR: u64 = 1 << 9;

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
unsafe fn save<const N: usize>(a: &mut Area<N>, mask: u32) {
    unsafe {
        asm!("xsave64 [{area}]", "stmxcsr [{area} + 24]",
            area = in(reg) a.0.as_mut_ptr(), in("eax") mask, in("edx") 0u32,
            options(nostack, preserves_flags))
    }
}

#[inline(always)]
unsafe fn restore<const N: usize>(a: &Area<N>, mask: u32) {
    unsafe {
        // LDMXCSR can change the six FP exception flags. These count
        // toward Rust's preserves_flags contract as well as EFLAGS.
        asm!("xrstor64 [{area}]", "ldmxcsr [{area} + 24]",
            area = in(reg) a.0.as_ptr(), in("eax") mask, in("edx") 0u32,
            options(nostack))
    }
}

fn plan(old: u64, supported: u32, vnni: bool) -> Option<Plan> {
    Plan::for_worker(old, supported, vnni, |n| {
        let p = __cpuid_count(0xd, n);
        (p.eax, p.ebx, p.ecx)
    })
}

fn access() -> Option<(u64, u64)> {
    let (cs, cr0): (u16, u64);
    unsafe { asm!("mov {0:x}, cs",out(reg) cs,options(nostack,preserves_flags)) };
    if cs & 3 != 0 {
        return None;
    }
    unsafe { asm!("mov {}, cr0",out(reg) cr0,options(nostack,preserves_flags)) };
    Some((cr0, unsafe { cr4() }))
}

// SAFETY: CPL0, XSAVE supported. The closure must not use Boot Services,
// allocate, wait for another CPU, or leave an altered XCR0 behind.
unsafe fn with_xsave<T>(old_cr4: u64, run: impl FnOnce(u64) -> T) -> (T, bool) {
    let flags: u64;
    unsafe {
        asm!("pushfq","pop {}","cli",out(reg) flags);
        if old_cr4 & OSXSAVE == 0 {
            set_cr4(old_cr4 | OSXSAVE);
        }
        let old = xcr0();
        let result = run(old);
        let mut ok = xcr0() == old;
        if old_cr4 & OSXSAVE == 0 {
            set_cr4(old_cr4);
        }
        ok &= cr4() == old_cr4;
        if flags & IF != 0 {
            asm!("sti", options(nostack));
        }
        (result, ok)
    }
}

// Inspect the firmware's real XCR0, even if CR4.OSXSAVE was clear. Return
// only configuration flags, never saved register values or addresses.
pub(super) fn status(supported: u32) -> Result<[u64; 8], &'static str> {
    let (cr0, cr) = access().ok_or("ERROR state privilege")?;
    let mut result = [
        u64::from(supported != 0),
        cr0 & 12,
        u64::from(cr & OSFXSR != 0),
        u64::from(cr & OSXSAVE != 0),
        0,
        u64::from(supported),
        0,
        0,
    ];
    if supported != 0 && cr0 & 12 == 0 && cr & OSFXSR != 0 {
        let (old, ok) = unsafe { with_xsave(cr, |x| x) };
        if !ok {
            return Err("ERROR state restore");
        }
        result[4] = old;
        if let Some(p) = plan(old, supported, false) {
            result[6] = u64::from(p.mask);
            result[7] = p.size() as u64;
        }
    }
    Ok(result)
}

// Keep the large image off the ordinary AP path. Standard XSAVE only
// touches requested components. Both headers are initially zero.
#[inline(never)]
unsafe fn guarded<const N: usize>(
    job: &Job<'_>,
    first: Option<usize>,
    limit: usize,
    p: Plan,
) -> (usize, bool) {
    let mut before = Area([0; N]);
    let mut after = Area([0; N]);
    unsafe {
        save(&mut before, p.mask);
        let rows = worker(job, first, limit);
        restore(&before, p.mask);
        save(&mut after, p.mask);
        (rows, p.same(&before, &after))
    }
}

/// SAFETY: executing in our UEFI application on the CPU whose XSAVE,
/// XMM, YMM and AVX2 support the caller just checked.
pub(super) unsafe fn execute(
    job: &Job<'_>,
    counts: &Vectors,
    first: Option<usize>,
    limit: usize,
    supported: u32,
    layout: Option<&Layout>,
) -> bool {
    let Some((cr0, cr)) = access() else {
        return false;
    };
    if cr0 & 12 != 0 || cr & OSFXSR == 0 {
        return false;
    }
    // SAFETY: CPU-local transition and a single return path to firmware.
    // VNNI uses the extended plan even if an AP entered with only x87
    // enabled. Restore the full saved context before reverting XCR0.
    let vnni = job.trial.is_some_and(|t| t.port.vnni());
    let (ran, back) = unsafe {
        with_xsave(cr, |old| {
            // Validate *this* entry's XCR0 even with a local CPUID table.
            let p = match layout {
                Some(table) if vnni => table.plan(old, supported),
                _ => plan(old, supported, vnni),
            }?;
            if p.active != old {
                set_xcr0(p.active);
            }
            let result = if xcr0() == p.active {
                let (rows, same) = if p.size() == SMALL {
                    guarded::<SMALL>(job, first, limit, p)
                } else {
                    guarded::<LARGE>(job, first, limit, p)
                };
                Some((rows, same, old != p.active || cr & OSXSAVE == 0))
            } else {
                None
            };
            if p.active != old {
                set_xcr0(old);
            }
            result
        })
    };
    if !back {
        counts.broken.store(true, Ordering::Release);
    }
    let Some((rows, same, changed)) = ran else {
        return false;
    };
    counts.entered.fetch_add(1, Ordering::Relaxed);
    if changed {
        counts.changed.fetch_add(1, Ordering::Relaxed);
    }
    if back && same {
        counts.restored.fetch_add(1, Ordering::Relaxed);
    } else {
        counts.broken.store(true, Ordering::Release);
    }
    counts.rows.fetch_add(rows, Ordering::Relaxed);
    true
}

// One validated GQA group or gate row on the BSP. No allocation,
// firmware call, or synchronization while interrupts are off.
#[inline(never)]
pub(super) fn wide_guard(run: impl FnOnce()) -> bool {
    wide_guard_with(super::hardware(true), None, run)
}

// Use the cached layout only on the logical CPU that supplied it. CR0,
// CR4, IF, XCR0, contents and readback are still checked at each entry.
#[inline(never)]
pub(super) fn wide_guard_with(supported: u32, layout: Option<&Layout>, run: impl FnOnce()) -> bool {
    if supported == 0 {
        return false;
    }
    let Some((cr0, cr)) = access() else {
        return false;
    };
    if cr0 & 12 != 0 || cr & OSFXSR == 0 {
        return false;
    }
    let mut before = Area([0; LARGE]);
    let mut after = Area([0; LARGE]);
    // SAFETY: processor-local hardware, privilege and XSAVE checks above.
    let (same, back) = unsafe {
        with_xsave(cr, |old| {
            let checked = match layout {
                Some(l) => l.plan(old, supported),
                None => plan(old, supported, true),
            };
            let Some(p) = checked else {
                return false;
            };
            if p.size() != LARGE || p.active & 0xe7 != 0xe7 || p.mask != 0xe4 {
                return false;
            }
            if p.active != old {
                set_xcr0(p.active);
            }
            let matched = if xcr0() == p.active {
                save(&mut before, p.mask);
                run();
                restore(&before, p.mask);
                save(&mut after, p.mask);
                p.same(&before, &after)
            } else {
                false
            };
            if p.active != old {
                set_xcr0(old);
            }
            matched
        })
    };
    same && back
}

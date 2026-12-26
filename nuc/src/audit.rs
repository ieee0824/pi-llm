//! Run the two halves on two APs where possible. These are CPU workers;
//! neither an Intel graphics device nor a DRAM timing model is emulated.
use crate::{memory::Pages, Check};
use core::{ffi::c_void, time::Duration};
use pillm_nuc::layout::{self, Rule, Split};
use uefi::{
    boot::{self, AllocateType, MemoryType},
    mem::memory_map::MemoryMap,
    println,
    proto::pi::mp::MpServices,
};

extern "efiapi" fn worker(arg: *mut c_void) {
    // SAFETY: synchronous StartupAllAPs keeps this immutable job and the
    // backing pages alive. Only the atomic ticket/output words are mutable.
    unsafe { &*arg.cast::<Split<'_>>() }.worker();
}

fn multiprocessor() -> Option<boot::ScopedProtocol<MpServices>> {
    boot::get_handle_for_protocol::<MpServices>()
        .ok()
        .and_then(|h| boot::open_protocol_exclusive::<MpServices>(h).ok())
        .filter(|m| m.get_number_of_processors().is_ok_and(|p| p.enabled >= 3))
}

fn dispatch(mp: &MpServices, job: &Split<'_>) -> Check<()> {
    // No event: wait here until every AP is finished or stopped.
    let arg = core::ptr::from_ref(job).cast_mut().cast();
    mp.startup_all_aps(false, worker, arg, None, Some(Duration::from_secs(30)))
        .map_err(|_| "AP dispatch")
}

/// Verification mode for all layers. One page-aligned gate image is reused
/// only after both readers have finished. There is no single-CPU fallback.
pub struct Live {
    mp: boot::ScopedProtocol<MpServices>,
    scratch: Pages,
    rule: Rule,
    calls: usize,
    rows: usize,
}

impl Live {
    pub fn new(rule: Rule) -> Check<Self> {
        let mp = multiprocessor().ok_or("need two APs")?;
        let mut scratch = Pages::new(AllocateType::AnyPages, layout::BYTES)?;
        println!(
            "NUC SPLIT {rule:?} addr={:#x} workers=ap2",
            scratch.bytes().as_ptr() as usize
        );
        Ok(Self {
            mp,
            scratch,
            rule,
            calls: 0,
            rows: 0,
        })
    }

    pub fn report(&self) -> alloc::string::String {
        alloc::format!(
            "NUC SPLIT {:?} calls={} rows={}",
            self.rule,
            self.calls,
            self.rows
        )
    }
}

impl pillm_nuc::GateVerifier for Live {
    fn check(&mut self, src: &[u8], input: &[f32], gate: &mut [f32]) -> Check<()> {
        let placed = layout::place(src, self.scratch.bytes(), self.rule)?;
        if !matches!(
            (self.rule, placed.bit6, placed.xor8),
            (Rule::Bit6, layout::LINES, _) | (Rule::Xor8, _, layout::LINES)
        ) {
            return Err("gate placement");
        }
        let job = Split::new(placed, input);
        dispatch(&self.mp, &job)?;
        job.publish(gate)?;
        self.calls += 1;
        self.rows += gate.len();
        Ok(())
    }
}

fn high() -> Check<Option<Pages>> {
    let map = boot::memory_map(MemoryType::LOADER_DATA).map_err(|_| "memory map")?;
    let size = layout::BYTES.next_multiple_of(4096) as u64;
    // A firmware may split the 64-bit range. Try the highest fit first.
    let mut ranges = map
        .entries()
        .filter(|d| d.ty == MemoryType::CONVENTIONAL)
        .filter_map(|d| {
            let end = d.phys_start + d.page_count * 4096;
            let start = d.phys_start.max(1u64 << 32);
            (start + size <= end).then(|| end - size)
        })
        .collect::<alloc::vec::Vec<_>>();
    if ranges.is_empty() {
        return Ok(None);
    }
    ranges.sort_unstable();
    for address in ranges.into_iter().rev() {
        if let Ok(p) = Pages::new(AllocateType::Address(address), layout::BYTES) {
            return Ok(Some(p));
        }
    }
    Err("high pages")
}

pub fn run(model: &[u8]) -> Check<()> {
    inspect(model, None)
}

// Host inspection is opt-in. Never release or rewrite the pages while the
// independent reader is checking them. The host supplies no addresses.
pub fn banks(model: &[u8], link: &mut dyn crate::io::Link) -> Check<()> {
    link.send("READY pillm-nuc/1")?;
    inspect(model, Some(link))?;
    link.send("BYE")
}

fn snapshot(link: &mut dyn crate::io::Link, message: &str) -> Check<()> {
    link.send(message)?;
    let deadline = crate::io::Deadline::new(30)?;
    for want in b"NEXT\n" {
        let mut b = [0];
        if link.read(&mut b, &deadline)? != 1 || b[0] != *want {
            return Err("snapshot ack");
        }
    }
    Ok(())
}

fn inspect(model: &[u8], mut link: Option<&mut dyn crate::io::Link>) -> Check<()> {
    let source = &model[layout::OFFSET..][..layout::BYTES];
    let reference = layout::reference(source);
    let input = layout::fixed_input();
    let mp = multiprocessor();
    if link.is_some() && mp.is_none() {
        return Err("need two APs");
    }
    let workers = if mp.is_some() { "ap2" } else { "serial" };
    println!(
        "NUC AUDIT gate={} bytes={} lines={} workers={workers}",
        layout::OFFSET,
        layout::BYTES,
        layout::LINES
    );
    let (src, rows) = layout::checksums(source, &reference);
    println!("NUC CRC gate={src:08x} output={rows:08x}");
    for high_mem in [false, true] {
        let mut buf = if high_mem {
            let Some(p) = high()? else {
                if link.is_some() {
                    return Err("need high RAM");
                }
                println!("NUC SKIP high-memory");
                continue;
            };
            p
        } else {
            Pages::new(AllocateType::MaxAddress(u32::MAX as u64), layout::BYTES)?
        };
        let bytes = buf.bytes();
        let base = bytes.as_ptr() as usize;
        if (base >= 1 << 32) != high_mem {
            return Err("page range");
        }
        for rule in [Rule::Linear, Rule::Bit6, Rule::Xor8] {
            let placed = layout::place(source, bytes, rule)?;
            let counts = (placed.bit6, placed.xor8);
            let job = Split::new(placed, &input);
            if let Some(mp) = &mp {
                dispatch(mp, &job)?;
            } else {
                job.worker();
                job.worker();
            }
            job.verify(&reference)?;
            println!(
                "NUC LAYOUT {base:#x} {rule:?} {} {} rows={}",
                counts.0,
                counts.1,
                layout::ROWS
            );
            let n = layout::LINES;
            let expected = match rule {
                Rule::Linear => (n / 2, n / 2),
                Rule::Bit6 => (n, n / 2),
                Rule::Xor8 => (n / 2, n),
            };
            if counts != expected {
                return Err("placement counts");
            }
            if let Some(l) = link.as_deref_mut() {
                snapshot(l, &alloc::format!("SNAP {rule:?} {base:#x}"))?;
            }
        }
    }
    if let Some(link) = link {
        let half = layout::BYTES / 2;
        let mut lo = Pages::new(AllocateType::MaxAddress(u32::MAX as u64), half)?;
        let mut hi = high()?.ok_or("need high RAM")?;
        let a = lo.bytes().as_ptr() as usize;
        let b = hi.bytes().as_ptr() as usize;
        let placed =
            layout::place_parts(source, lo.bytes(), &mut hi.bytes()[..half], Rule::Linear)?;
        let job = Split::new(placed, &input);
        dispatch(mp.as_deref().ok_or("need two APs")?, &job)?;
        job.verify(&reference)?;
        snapshot(link, &alloc::format!("SNAP Pair {a:#x} {b:#x}"))?;
    }
    println!("NUC AUDIT verified");
    Ok(())
}

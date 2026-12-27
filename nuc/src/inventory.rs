//! Non-identifying, read-only firmware inventory. No serial numbers, asset
//! strings, system UUIDs, configuration writes, PCI BAR probing or MMIO.
use alloc::string::String;
use core::{
    arch::x86_64::{__cpuid, __cpuid_count, _xgetbv},
    ffi::c_void,
    fmt::Write,
    ptr,
};
use uefi::{
    boot::{self, MemoryType, OpenProtocolAttributes, OpenProtocolParams, SearchType},
    guid,
    mem::memory_map::MemoryMap,
    proto::{
        console::{gop::GraphicsOutput, serial::Serial},
        network::snp::SimpleNetwork,
        pci::root_bridge::PciRootBridgeIo,
        pi::mp::MpServices,
        unsafe_protocol,
    },
    Handle, Identify, Status,
};

fn count(id: uefi::Guid) -> usize {
    boot::locate_handle_buffer(SearchType::ByProtocol(&id)).map_or(0, |handles| handles.len())
}

pub fn basic() -> uefi::Result<String> {
    let mut out = String::new();
    let f = __cpuid(1);
    let extended = if __cpuid(0).eax >= 7 {
        __cpuid_count(7, 0).ebx
    } else {
        0
    };
    let xcr0 = if f.ecx & (1 << 27) != 0 {
        // SAFETY: OSXSAVE indicates XGETBV is enabled. No registers are changed.
        unsafe { _xgetbv(0) }
    } else {
        0
    };
    writeln!(
        out,
        "CPU sse2={} ssse3={} avx2_hw={} avx512f_hw={} xcr0={:#x} signature={:08x}",
        f.edx >> 26 & 1,
        f.ecx >> 9 & 1,
        extended >> 5 & 1,
        extended >> 16 & 1,
        xcr0,
        f.eax
    )
    .unwrap();
    let map = boot::memory_map(MemoryType::LOADER_DATA)?;
    let free: u64 = map
        .entries()
        .filter(|e| e.ty == MemoryType::CONVENTIONAL)
        .map(|e| e.page_count * 4096)
        .sum();
    writeln!(out, "MEMORY conventional_mib={}", free >> 20).unwrap();
    let tcp = guid!("00720665-67eb-4a99-baf7-d3c33a1c7cc9");
    writeln!(
        out,
        "PROTO snp={} tcp4_binding={} serial={} mp={} gop={}",
        count(SimpleNetwork::GUID),
        count(tcp),
        count(Serial::GUID),
        count(MpServices::GUID),
        count(GraphicsOutput::GUID)
    )
    .unwrap();
    if let Ok(mp) = boot::get_handle_for_protocol::<MpServices>()
        .and_then(|h| boot::open_protocol_exclusive::<MpServices>(h))
    {
        if let Ok(cores) = mp.get_number_of_processors() {
            writeln!(out, "MP total={} enabled={}", cores.total, cores.enabled).unwrap();
        }
    }
    Ok(out)
}

fn params(handle: Handle) -> OpenProtocolParams {
    OpenProtocolParams {
        handle,
        agent: boot::image_handle(),
        controller: None,
    }
}

fn pci(out: &mut String) -> uefi::Result {
    let mut seen = alloc::collections::BTreeSet::new();
    for h in boot::find_handles::<PciRootBridgeIo>()? {
        // SAFETY: the BSP alone holds this handle during synchronous read-only
        // queries. No connection, disconnection or driver changes until drop.
        let mut root = unsafe {
            boot::open_protocol::<PciRootBridgeIo>(params(h), OpenProtocolAttributes::GetProtocol)
        }?;
        let seg = root.segment_nr();
        for a in root.enumerate()?.iter() {
            if !seen.insert((seg, *a)) {
                continue;
            }
            let class = root.pci().read_one::<u32>(a.with_register(8))? >> 8;
            let name = match class >> 8 {
                0x0108 => "nvme",
                0x0106 => "sata",
                0x0200 => "ethernet",
                0x0300..=0x03ff => "display",
                0x0c03 => "usb",
                _ => continue,
            };
            let id = root.pci().read_one::<u32>(*a)?;
            writeln!(
                out,
                "PCI {} {:04x}:{:02x}:{:02x}.{} id={:04x}:{:04x} class={:06x}",
                name,
                seg,
                a.bus,
                a.dev,
                a.fun,
                id & 65535,
                id >> 16,
                class
            )
            .unwrap();
        }
    }
    Ok(())
}

// PI SMBIOS protocol, through GetNext (EDK II MdePkg/Include/Protocol/Smbios.h).
// The first three function pointers are Add, UpdateString and Remove.
#[repr(C)]
#[unsafe_protocol("03583ff6-cb36-4940-947e-b9b39f4afaf7")]
struct Smbios {
    unused: [*const c_void; 3],
    next: unsafe extern "efiapi" fn(
        *const Self,
        *mut u16,
        *const u8,
        *mut *const u8,
        *mut *mut c_void,
    ) -> Status,
    major: u8,
    minor: u8,
}

fn memory(out: &mut String) -> uefi::Result {
    let h = boot::get_handle_for_protocol::<Smbios>()?;
    // SAFETY: Smbios is used only to read records before starting other CPUs
    // or changing driver connections. We never add, edit or remove a record.
    let p =
        unsafe { boot::open_protocol::<Smbios>(params(h), OpenProtocolAttributes::GetProtocol) }?;
    let (mut devices, mut unknown, mut kib, mut mapped) = (0, 0, 0u64, 0);
    for kind in [17u8, 20] {
        let mut handle = 0xfffeu16;
        for idx in 0..=64 {
            let mut raw = ptr::null();
            // SAFETY: protocol ABI above. GetNext returns a firmware-owned
            // record valid until the next update. Copy no trailing strings.
            let status = unsafe { (p.next)(&*p, &mut handle, &kind, &mut raw, ptr::null_mut()) };
            if status == Status::NOT_FOUND {
                break;
            }
            if status != Status::SUCCESS || raw.is_null() || idx == 64 {
                return Err(Status::DEVICE_ERROR.into());
            }
            // SAFETY: all SMBIOS records have a four-byte header, including
            // their formatted length at offset 1. Only that region is used.
            let r = unsafe { core::slice::from_raw_parts(raw, *raw.add(1) as usize) };
            if r.first() != Some(&kind) || r.len() < 4 {
                return Err(Status::DEVICE_ERROR.into());
            }
            if kind == 17 {
                match pillm_nuc::dimm_kib(r) {
                    Some(0) => continue,
                    Some(size) => {
                        devices += 1;
                        kib += size;
                        writeln!(out, "DIMM handle={handle:04x} kib={size}").unwrap();
                    }
                    None => unknown += 1,
                }
            } else if r.len() >= 19 {
                mapped += 1;
                writeln!(
                    out,
                    "MAP device={:04x} position={} depth={}",
                    u16::from_le_bytes([r[12], r[13]]),
                    r[17],
                    r[18]
                )
                .unwrap();
            }
        }
    }
    writeln!(
        out,
        "SMBIOS devices={devices} unknown={unknown} total_kib={kib} maps={mapped}"
    )
    .unwrap();
    Ok(())
}

pub fn detail(out: &mut String) {
    if let Err(e) = pci(out) {
        writeln!(out, "PCI unavailable {:?}", e.status()).unwrap();
    }
    if let Err(e) = memory(out) {
        writeln!(out, "SMBIOS unavailable {:?}", e.status()).unwrap();
    }
}

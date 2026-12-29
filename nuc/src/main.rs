#![no_main]
#![no_std]

extern crate alloc;

mod audit;
mod ethernet;
mod inventory;
mod io;
mod memory;
#[cfg(feature = "qwen4")]
mod qwen4_efi;
#[cfg(feature = "native-restart")]
mod restart_efi;
mod transfer;
mod transport;

use memory::Pages;
use pillm_nuc::layout::Rule;
use pillm_nuc::{validate, MODEL_CRC, MODEL_LEN};
use uefi::boot::{self, AllocateType};
use uefi::prelude::*;
use uefi::proto::console::serial::Serial;
use uefi::proto::media::file::{Directory, File, FileAttribute, FileInfo, FileMode, RegularFile};
use uefi::{println, CStr16};

type Check<T> = Result<T, &'static str>;

fn open(dir: &mut Directory, name: &CStr16) -> uefi::Result<RegularFile> {
    dir.open(name, FileMode::Read, FileAttribute::empty())?
        .into_regular_file()
        .ok_or_else(|| Status::INVALID_PARAMETER.into())
}

fn read(file: &mut RegularFile, buf: &mut [u8]) -> Check<()> {
    for chunk in buf.chunks_mut(1024 * 1024) {
        let n = file.read(chunk).map_err(|_| "file read")?;
        if n != chunk.len() {
            return Err("short file");
        }
    }
    Ok(())
}

fn run() -> Check<()> {
    let mut info = inventory::basic().map_err(|_| "probe")?;
    for s in info.lines() {
        println!("NUC {s}");
    }
    let mut fs = boot::get_image_file_system(boot::image_handle()).map_err(|_| "filesystem")?;
    let mut root = fs.open_volume().map_err(|_| "volume")?;
    let mut cfg = match open(&mut root, cstr16!("nuc.cfg")) {
        Ok(file) => file,
        Err(e) if e.status() == Status::NOT_FOUND => {
            let n = info.len();
            inventory::detail(&mut info);
            for s in info[n..].lines() {
                println!("NUC {s}");
            }
            return Ok(());
        }
        Err(_) => return Err("config open"),
    };
    let mut raw = [0u8; 256];
    let n = cfg.read(&mut raw).map_err(|_| "config read")?;
    if n == raw.len() {
        return Err("config length");
    }
    let mode = core::str::from_utf8(&raw[..n])
        .map_err(|_| "config utf8")?
        .trim();
    if let Some(transport) = mode.strip_prefix("info ") {
        inventory::detail(&mut info);
        boot::set_watchdog_timer(0, 0x10000, None).map_err(|_| "watchdog")?;
        return connect(transport, io::Task::Info(&info), None);
    }
    if mode == "ram serial" {
        inventory::detail(&mut info);
        boot::set_watchdog_timer(0, 0x10000, None).map_err(|_| "watchdog")?;
        return connect("serial", io::Task::Ram(&info, Default::default()), None);
    }
    if let Some(config) = mode.strip_prefix("ram tcp ") {
        inventory::detail(&mut info);
        boot::set_watchdog_timer(0, 0x10000, None).map_err(|_| "watchdog")?;
        println!("NUC RAM waiting for model");
        return io::network(config, io::Task::Ram(&info, Default::default()), &mut None);
    }
    let mut file = open(&mut root, cstr16!("model.sfm")).map_err(|_| "model open")?;
    if file
        .get_boxed_info::<FileInfo>()
        .map_err(|_| "model info")?
        .file_size()
        != MODEL_LEN as u64
    {
        return Err("model length");
    }
    boot::set_watchdog_timer(0, 0x10000, None).map_err(|_| "watchdog")?;
    let mut storage = Pages::new(AllocateType::AnyPages, MODEL_LEN)?;
    let model = storage.bytes();
    println!(
        "NUC READ bytes={} addr={:#x}",
        model.len(),
        model.as_ptr() as usize
    );
    read(&mut file, model)?;
    validate(model)?;
    println!("NUC MODEL QW41 {} {:08x}", model.len(), MODEL_CRC);
    if mode == "banks" {
        return serial(|port| audit::banks(model, port));
    }
    if mode == "layout" {
        return audit::run(model);
    }
    let mode = if let Some(m) = mode.strip_prefix("audit ") {
        audit::run(model)?;
        m
    } else {
        mode
    };
    let (mode, rule) = if let Some(m) = mode.strip_prefix("bit6 ") {
        (m, Some(Rule::Bit6))
    } else if let Some(m) = mode.strip_prefix("xor8 ") {
        (m, Some(Rule::Xor8))
    } else {
        (mode, None)
    };
    connect(mode, io::Task::Model(model), rule)
}

fn connect(mode: &str, mut task: io::Task<'_>, rule: Option<Rule>) -> Check<()> {
    let mut verifier = rule.map(audit::Live::new).transpose()?;
    match mode {
        "serial" => serial(|port| {
            io::serve(port, &mut task, &mut verifier)?;
            if let Some(v) = verifier.as_ref() {
                io::Link::send(port, &v.report())?;
            }
            Ok(())
        }),
        s if s.starts_with("tcp ") => {
            io::network(&s[4..], task, &mut verifier)?;
            if let Some(v) = verifier.as_ref() {
                println!("{}", v.report());
            }
            Ok(())
        }
        _ => Err("config mode"),
    }
}

fn serial(run: impl FnOnce(&mut Serial) -> Check<()>) -> Check<()> {
    let h = boot::get_handle_for_protocol::<Serial>().map_err(|_| "no serial")?;
    let mut port = boot::open_protocol_exclusive::<Serial>(h).map_err(|_| "serial busy")?;
    // Exclusive Serial I/O detaches OVMF's console splitter. Finish on the
    // same UART before handing it back, even after a protocol error.
    let result = match run(&mut port) {
        Ok(()) => io::Link::send(&mut *port, "NUC PASS"),
        Err(e) => {
            let _ = io::Link::send(&mut *port, &alloc::format!("NUC FAIL {e}"));
            Err(e)
        }
    };
    drop(port);
    let _ = boot::connect_controller(h, None, None, true);
    result
}

#[entry]
fn main() -> Status {
    uefi::helpers::init().unwrap();
    println!("NUC START x64-uefi");
    let result = run();
    #[cfg(feature = "native-ring")]
    if pillm_nuc::igpu::power_off_only() {
        // No chain load with residual engine state or uncertain DMA. The
        // watchdog was disabled by RAM mode before accepting requests.
        // Do not let firmware console output alias a submitted command page.
        #[cfg(not(feature = "native-surface"))]
        println!("NUC GPU test stopped. Power off this NUC.");
        loop {
            boot::stall(core::time::Duration::from_millis(100));
        }
    }
    match result {
        Ok(()) => {
            println!("NUC PASS");
            Status::SUCCESS
        }
        Err(e) => {
            println!("NUC FAIL {e}");
            Status::ABORTED
        }
    }
}

#[panic_handler]
fn panic(info: &core::panic::PanicInfo) -> ! {
    println!("NUC PANIC {}", info);
    loop {
        core::hint::spin_loop();
    }
}

//! Fixed USB-only EFI selector. No filesystem writes, no boot variables.
#![no_std]
#![no_main]
extern crate alloc;

use alloc::vec::Vec;
use core::time::Duration;
use uefi::{
    boot::{self, LoadImageSource},
    prelude::*,
    println,
    proto::{
        console::text::Key,
        device_path::{
            build::{media::FilePath, DevicePathBuilder},
            DevicePath,
        },
        loaded_image::LoadedImage,
        BootPolicy,
    },
    CStr16,
};

fn choice() -> bool {
    println!("PILLM    G: Intel GPU test (Linux in RAM)   C: original CPU EFI");
    println!("Default in 6 seconds: GPU test. No OS installation.");
    for _ in 0..120 {
        let key = system::with_stdin(|i| i.read_key().ok().flatten());
        if let Some(Key::Printable(ch)) = key {
            match char::from(ch) {
                'c' | 'C' => return false,
                'g' | 'G' => return true,
                _ => {}
            }
        }
        boot::stall(Duration::from_millis(50));
    }
    true
}

fn child(file: &CStr16) -> uefi::Result<Handle> {
    let me = boot::image_handle();
    let volume = boot::open_protocol_exclusive::<LoadedImage>(me)?
        .device()
        .ok_or(Status::NOT_FOUND)?;
    let mut storage = Vec::new();
    let mut builder = DevicePathBuilder::with_vec(&mut storage);
    {
        let device = boot::open_protocol_exclusive::<DevicePath>(volume)?;
        for node in device.node_iter() {
            builder = builder.push(&node).map_err(|_| Status::INVALID_PARAMETER)?;
        }
    }
    let path = builder
        .push(&FilePath { path_name: file })
        .and_then(|p| p.finalize())
        .map_err(|_| Status::INVALID_PARAMETER)?;
    boot::load_image(
        me,
        LoadImageSource::FromDevicePath {
            device_path: path,
            boot_policy: BootPolicy::ExactMatch,
        },
    )
}

fn run() -> uefi::Result {
    if !choice() {
        println!("PILLM selected CPU");
        return boot::start_image(child(cstr16!("\\EFI\\PILLM\\CPU.EFI"))?);
    }
    println!("PILLM selected GPU RAM test");
    let image = child(cstr16!("\\EFI\\PILLM\\KERNEL.EFI"))?;
    let options: &'static CStr16 = cstr16!("initrd=\\EFI\\PILLM\\ROOT.GZ rdinit=/init console=ttyS0,115200 console=tty0 efi=noruntime ipv6.disable=1 module_blacklist=nvme,ahci,usb_storage,uas,sd_mod,virtio_blk loglevel=4 panic=0");
    {
        let mut loaded = boot::open_protocol_exclusive::<LoadedImage>(image)?;
        // SAFETY: a NUL-terminated UTF-16 literal in the parent image, live
        // throughout StartImage, with the length measured in bytes.
        unsafe {
            loaded.set_load_options(options.as_ptr().cast(), options.num_bytes() as u32);
        }
    }
    boot::start_image(image)
}

#[entry]
fn main() -> Status {
    uefi::helpers::init().unwrap();
    match run() {
        Ok(()) => Status::SUCCESS,
        Err(e) => {
            println!("PILLM boot error: {:?}", e.status());
            boot::stall(Duration::from_secs(8));
            e.status()
        }
    }
}

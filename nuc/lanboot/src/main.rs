//! One fixed, opt-in removable-media launcher for pi-llm.
#![no_std]
#![no_main]
extern crate alloc;
#[path = "../../src/ethernet.rs"]
mod ethernet;
#[path = "../../src/transport.rs"]
mod transport;

use alloc::{format, string::String, vec::Vec};
use core::fmt::Write;
use pillm_lanboot::{Manifest, HEADER};
use transport::{Deadline, Link};
use uefi::{
    boot::{self, LoadImageSource},
    prelude::*,
    println,
    proto::{
        device_path::{
            build::{media::FilePath, DevicePathBuilder},
            DevicePath,
        },
        loaded_image::LoadedImage,
        rng::Rng,
    },
};

type Check<T> = Result<T, &'static str>;
const PEER: &str = "10.0.2.15 10.0.2.100 24042";
const KEY: &[u8; 32] = include_bytes!(env!("PILLM_LAN_PUBKEY"));

fn nonce() -> Check<[u8; 32]> {
    let mut n = [0u8; 32];
    if let Ok(h) = boot::get_handle_for_protocol::<Rng>() {
        if let Ok(mut rng) = boot::open_protocol_exclusive::<Rng>(h) {
            if rng.get_rng(None, &mut n).is_ok() && n != [0; 32] {
                return Ok(n);
            }
        }
    }
    // Some firmware omits EFI_RNG_PROTOCOL on the same x64 hardware.
    // Never substitute a counter, an IP address or the time as the nonce.
    use core::arch::x86_64::{__cpuid, _rdrand64_step};
    if __cpuid(1).ecx & (1 << 30) == 0 {
        return Err("no RNG");
    }
    for slot in n.chunks_exact_mut(8) {
        let mut value = 0u64;
        // SAFETY: CPUID above checked hardware RDRAND support.
        if !(0..10).any(|_| unsafe { _rdrand64_step(&mut value) == 1 }) {
            return Err("RDRAND");
        }
        slot.copy_from_slice(&value.to_le_bytes());
    }
    if n == [0; 32] {
        return Err("no nonce");
    }
    Ok(n)
}

fn hex(bytes: &[u8]) -> String {
    let mut s = String::with_capacity(2 * bytes.len());
    for v in bytes {
        write!(s, "{v:02x}").unwrap();
    }
    s
}

fn receive(link: &mut impl Link) -> Check<Vec<u8>> {
    fn exact(link: &mut impl Link, buf: &mut [u8], seconds: u64) -> Check<()> {
        let limit = Deadline::new(seconds)?;
        let mut pos = 0;
        while pos < buf.len() {
            let n = link.read(&mut buf[pos..], &limit)?;
            if n == 0 {
                return Err("short");
            }
            pos += n;
        }
        Ok(())
    }
    let nonce = nonce()?;
    link.send(&format!(
        "READY pillm-lanboot/1 {} {}",
        hex(&nonce),
        hex(KEY)
    ))?;
    let mut header = [0u8; HEADER];
    exact(link, &mut header, 20)?;
    let manifest = Manifest::verify(KEY, &nonce, &header)?;
    let mut bytes = Vec::new();
    bytes
        .try_reserve_exact(manifest.size())
        .map_err(|_| "memory")?;
    bytes.resize(manifest.size(), 0);
    link.send(&format!("SEND efi {}", bytes.len()))?;
    exact(link, &mut bytes, 90)?;
    let digest = manifest.check(&bytes)?;
    link.send(&format!("VERIFIED {}", hex(&digest)))?;
    println!("Verified pi-llm EFI {}", hex(&digest));
    Ok(bytes)
}

fn load(bytes: &[u8]) -> uefi::Result<Handle> {
    let parent = boot::image_handle();
    let volume = boot::open_protocol_exclusive::<LoadedImage>(parent)?
        .device()
        .ok_or(Status::NOT_FOUND)?;
    let mut storage = Vec::new();
    let mut path = DevicePathBuilder::with_vec(&mut storage);
    {
        let device = boot::open_protocol_exclusive::<DevicePath>(volume)?;
        for node in device.node_iter() {
            path = path.push(&node).map_err(|_| Status::INVALID_PARAMETER)?;
        }
    }
    // Give the child its actual removable device for nuc.cfg. This is a
    // logical filename for firmware policy. No such file is created.
    let path = path
        .push(&FilePath {
            path_name: cstr16!("\\EFI\\PILLM\\RAM.EFI"),
        })
        .and_then(|p| p.finalize())
        .map_err(|_| Status::INVALID_PARAMETER)?;
    boot::load_image(
        parent,
        LoadImageSource::FromBuffer {
            buffer: bytes,
            file_path: Some(path),
        },
    )
}

fn run() -> Check<()> {
    boot::set_watchdog_timer(0, 0x10000, None).map_err(|_| "watchdog")?;
    loop {
        println!("PILLM LAN waiting for signed EFI on {PEER}");
        let mut image = None;
        // Drop the SNP lease and every socket before the app opens the NIC.
        let result = ethernet::run(
            PEER,
            true,
            |link| match receive(link) {
                Ok(bytes) => {
                    image = Some(bytes);
                    Ok(())
                }
                Err(e) => {
                    let _ = link.send(&format!("REJECT {e}"));
                    Err(e)
                }
            },
            || false,
        );
        // An idle bench with the Mac asleep should stay on USB. All of the
        // individual connection and receive deadlines are still bounded.
        if result == Err("timeout") {
            continue;
        }
        result?;
        let bytes = image.ok_or("empty")?;
        let app = load(&bytes).map_err(|e| {
            println!("LoadImage {:?}", e.status());
            "load"
        })?;
        drop(bytes);
        // A parked GPU diagnostic never returns to this loop.
        if let Err(e) = boot::start_image(app) {
            println!("StartImage returned {:?}", e.status());
            boot::stall(core::time::Duration::from_secs(2));
        }
    }
}

#[entry]
fn main() -> Status {
    uefi::helpers::init().unwrap();
    if let Err(e) = run() {
        println!("PILLM LAN stopped ({e})");
        return Status::ABORTED;
    }
    Status::SUCCESS
}

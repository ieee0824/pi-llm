//! One opt-in cold reset, only on the paired RAM bench. Do not relinquish
//! GPU allocations, chain-load an image, or write UEFI boot variables.
#[path = "../lanboot/src/nonce.rs"]
mod nonce;

use crate::{
    transport::{Deadline, Link},
    Check,
};
use alloc::{format, string::String};
use core::fmt::Write;
use pillm_nuc::{
    igpu::Lab,
    restart::{Boot, Challenge, Permit},
};
use uefi::{
    cstr16,
    runtime::{self, ResetType, VariableVendor},
    Status,
};

const KEY: &[u8; 32] = include_bytes!(env!("PILLM_LAN_PUBKEY"));

fn read_boot() -> Option<Boot> {
    let mut id = [0; 2];
    let mut order = [0; 1024];
    let mut next = [0; 2];
    let v = &VariableVendor::GLOBAL_VARIABLE;
    let (id, _) = runtime::get_variable(cstr16!("BootCurrent"), v, &mut id).ok()?;
    let (order, _) = runtime::get_variable(cstr16!("BootOrder"), v, &mut order).ok()?;
    let next = match runtime::get_variable(cstr16!("BootNext"), v, &mut next) {
        Ok((bytes, _)) => Some(&*bytes),
        Err(e) if e.status() == Status::NOT_FOUND => None,
        Err(_) => return None,
    };
    Boot::read(id, order, next)
}

fn hex(bytes: &[u8]) -> String {
    let mut s = String::with_capacity(bytes.len() * 2);
    for v in bytes {
        write!(&mut s, "{v:02x}").unwrap();
    }
    s
}

pub fn request(cmd: &str, lab: &Lab, link: &mut impl Link) -> Check<Option<Permit>> {
    let id = lab.count();
    let Some(boot) = read_boot() else {
        link.send("ERROR restart-boot-state")?;
        return Ok(None);
    };
    if cmd == "RESTART STATUS" {
        let next = boot
            .next
            .map_or_else(|| String::from("none"), |v| format!("{v:04x}"));
        link.send(&format!(
            "RESTART id={id} idle={} current={:04x} first={:04x} next={next}",
            u8::from(lab.restart_ready()),
            boot.current,
            boot.first
        ))?;
        return Ok(None);
    }
    if !lab.restart_ready() || !boot.accepts(id, cmd) {
        link.send("ERROR restart-not-ready")?;
        return Ok(None);
    }
    let n = nonce::nonce()?;
    let challenge = Challenge::new(id, boot, n, cmd).ok_or("restart challenge")?;
    let deadline = Deadline::new(20)?;
    link.send(&format!(
        "CHALLENGE cold id={id} boot={:04x} first={:04x} nonce={} key={}",
        boot.current,
        boot.first,
        hex(&n),
        hex(KEY)
    ))?;
    let mut signature = [0u8; 64];
    let mut received = 0;
    while received < signature.len() {
        let got = link.read(&mut signature[received..], &deadline)?;
        if got == 0 {
            return Err("short restart");
        }
        received += got;
    }
    // No state is retained on timeout or failure. A new connection needs
    // another fresh challenge even for the same completed GPU submission.
    deadline.check()?;
    let permit = read_boot()
        .filter(|_| lab.restart_ready())
        .and_then(|still| challenge.verify(KEY, &signature, (lab.count(), still)));
    if permit.is_some() {
        link.send(&format!("RESTARTING cold id={id}"))?;
    } else {
        link.send("ERROR restart-denied")?;
    }
    Ok(permit)
}

pub fn cold(_permit: Permit) -> ! {
    runtime::reset(ResetType::COLD, Status::SUCCESS, None)
}

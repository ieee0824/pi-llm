//! Shared guest code. All prompt processing and inference happen in the guest.
#![cfg_attr(target_os = "uefi", no_std)]

extern crate alloc;

use alloc::alloc::{alloc_zeroed, Layout};
use alloc::{boxed::Box, string::String};
use core::fmt::Write;

mod accel;
pub mod layout;
// These modules also compile on the Pi, where they have many optional ARM/QPU
// paths. Keep those features in the Pi crate. Here we take the full-vocab CPU path.
#[path = "../../ja/sarashina/src/checksum.rs"]
#[allow(unexpected_cfgs, dead_code)]
mod checksum;
#[path = "../../ja/sarashina/src/qwen/net.rs"]
#[allow(unexpected_cfgs, dead_code)]
mod net;
#[path = "../../ja/sarashina/src/qwen/sfm.rs"]
#[allow(unexpected_cfgs)]
mod sfm;
#[path = "../../ja/sarashina/src/qwen/text.rs"]
#[allow(unexpected_cfgs)]
mod text;

include!(concat!(env!("SARA_ASSETS"), "/index.rs"));
pub use sfm::validate;
pub const MAX_LINE: usize = text::INPUT + 6; // :4096 + space + hex
fn service() {}

/// The platform owns the scratch pages and the AP protocol. It may replace
/// only the gate values, before the shared activation code consumes them.
pub trait GateVerifier {
    fn check(&mut self, src: &[u8], input: &[f32], gate: &mut [f32]) -> Result<(), &'static str>;
}

#[cfg(target_os = "uefi")]
struct GateCheck<'a> {
    verifier: Option<&'a mut dyn GateVerifier>,
    result: Result<(), &'static str>,
}

pub struct Engine {
    tokenizer: text::Tokenizer,
    ids: [usize; CTX],
    net: net::Network,
}

impl Engine {
    pub fn new() -> Option<Box<Self>> {
        // SAFETY: Only numeric arrays/counters in this configuration. Zero
        // initializes all of them, including KV. Never construct 50 MiB on stack.
        let ptr = unsafe { alloc_zeroed(Layout::new::<Self>()).cast::<Self>() };
        if ptr.is_null() {
            None
        } else {
            Some(unsafe { Box::from_raw(ptr) })
        }
    }

    /// Handle one request. The caller supplies a validated, aligned QW41 file.
    /// A failed write is terminal. A malformed request leaves the session usable.
    pub fn answer(
        &mut self,
        file: &[u8],
        line: &str,
        #[cfg(target_os = "uefi")] verifier: Option<&mut dyn GateVerifier>,
        mut send: impl FnMut(&str) -> Result<(), &'static str>,
    ) -> Result<(), &'static str> {
        let (count, hex) = match parse(line) {
            Ok(v) => v,
            Err(e) => return send(e),
        };
        let n = match self.tokenizer.encode(hex, &mut self.ids) {
            Ok(n) if n + count <= CTX => n,
            Ok(_) | Err("context") => return send("ERROR context"),
            Err("utf8") => return send("ERROR utf8"),
            _ => return send("ERROR input"),
        };
        let mut out = String::from("INPUT");
        for id in &self.ids[..n] {
            write!(out, " {id}").unwrap();
        }
        send(&out)?;
        #[cfg(target_os = "uefi")]
        let mut check = GateCheck {
            verifier,
            result: Ok(()),
        };
        // Every request starts at zero. advance writes each KV position before reading it.
        let mut past = 0;
        let mut end = n;
        for step in 0..count {
            let mut best = None;
            while past < end {
                let upto = (past + BATCH).min(end);
                let mut result = Ok(());
                best = self.net.advance(
                    file,
                    past,
                    &self.ids[past..upto],
                    upto == end,
                    |layer| {
                        if result.is_ok() {
                            out.clear();
                            write!(out, "PROGRESS {upto} {layer}").unwrap();
                            result = send(&out);
                        }
                    },
                    #[cfg(target_os = "uefi")]
                    &mut check,
                );
                #[cfg(target_os = "uefi")]
                check.result?;
                result?;
                past = upto;
            }
            let p = best.ok_or("prediction")?;
            let eos = matches!(p.best, 151643 | 151645);
            out.clear();
            write!(
                out,
                "TOKEN {} {} {:08x} {:08x} ",
                p.best,
                p.second,
                p.score.to_bits(),
                p.runner.to_bits()
            )
            .unwrap();
            if eos {
                out.push('-');
            } else {
                text::emit(&[p.best], |b| write!(out, "{b:02x}").unwrap());
            }
            send(&out)?;
            if eos {
                return send("DONE eos");
            }
            if step + 1 < count {
                self.ids[end] = p.best;
                end += 1;
            }
        }
        send("DONE limit")
    }
}

fn parse(line: &str) -> Result<(usize, &str), &'static str> {
    let (count, hex) = line
        .strip_prefix(':')
        .and_then(|s| s.split_once(' '))
        .ok_or("ERROR frame")?;
    if count.len() > 4 || !count.bytes().all(|b| b.is_ascii_digit()) {
        return Err("ERROR limit");
    }
    let n = count.parse().map_err(|_| "ERROR limit")?;
    if !(1..=CTX).contains(&n) {
        return Err("ERROR limit");
    }
    Ok((n, hex))
}

/// SMBIOS 3.8 type 17, Size and Extended Size. None denotes unknown/invalid.
/// A zero size denotes an empty slot. No vendor strings are needed.
pub fn dimm_kib(r: &[u8]) -> Option<u64> {
    if r.first() != Some(&17) {
        return None;
    }
    let n = u16::from_le_bytes(r.get(12..14)?.try_into().ok()?);
    match n {
        0xffff => None,
        0x7fff => {
            let mib = u32::from_le_bytes(r.get(28..32)?.try_into().ok()?);
            (mib != 0 && mib < 0x8000_0000).then_some(u64::from(mib) * 1024)
        }
        0x8000..=0xfffe => Some(u64::from(n & 0x7fff)),
        _ => Some(u64::from(n) * 1024),
    }
}

#[test]
fn memory_device_capacity() {
    let mut r = [0u8; 32];
    r[0] = 17;
    for (field, want) in [
        (0u16, Some(0)),
        (0xffff, None),
        (0x8400, Some(1024)),
        (4096, Some(4096 * 1024)),
        (0x7fff, None),
    ] {
        r[12..14].copy_from_slice(&field.to_le_bytes());
        assert_eq!(dimm_kib(&r[..14]), want);
    }
    r[28..32].copy_from_slice(&32768u32.to_le_bytes());
    assert_eq!(dimm_kib(&r), Some(32768 * 1024));
    assert_eq!(dimm_kib(&r[..31]), None);
}

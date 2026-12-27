//! Shared guest code. All prompt processing and inference happen in the guest.
#![cfg_attr(target_os = "uefi", no_std)]

extern crate alloc;

use alloc::alloc::{alloc_zeroed, Layout};
use alloc::{boxed::Box, string::String};
use core::fmt::Write;

mod accel;
#[path = "../../ja/sarashina/src/qwen/previous.rs"]
mod history;
#[cfg(test)]
mod host;
pub mod layout;
pub mod model;
pub mod panel;
#[path = "../../ja/sarashina/src/prefix.rs"]
mod prefix;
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
mod trio;

include!(concat!(env!("SARA_ASSETS"), "/index.rs"));
pub use sfm::validate;
pub const MAX_LINE: usize = text::INPUT + 6 + 17; // :[@session]4096 + space + hex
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

#[derive(Default, Debug, Clone, Copy)]
pub struct Stats {
    pub proposed: usize,
    pub accepted: usize,
    pub dispatches: usize,
    pub fallbacks: usize,
    pub avx: panel::VectorStats,
}

pub struct Engine {
    tokenizer: text::Tokenizer,
    ids: [usize; CTX],
    net: net::Network,
    pub stats: Stats,
    prefix: prefix::Prefix,
    trio: trio::Trio,
}

impl Engine {
    pub fn new() -> Option<Box<Self>> {
        // SAFETY: Numeric arrays, counters and booleans only. Zero initializes
        // all of them, including KV and the optional draft's prepared flag.
        // Never construct the full inference workspace on the stack.
        let ptr = unsafe { alloc_zeroed(Layout::new::<Self>()).cast::<Self>() };
        if ptr.is_null() {
            None
        } else {
            Some(unsafe { Box::from_raw(ptr) })
        }
    }

    /// Protocol model/algorithm switches revoke the previous input. The
    /// underlying KV storage will be overwritten before it is used again.
    pub fn forget(&mut self) {
        self.prefix.begin();
    }

    /// Handle one request. The caller supplies a validated, aligned model.
    /// A failed write is terminal. A malformed request leaves the session usable.
    pub fn answer(
        &mut self,
        file: &[u8],
        line: &str,
        options: model::Options,
        #[cfg(target_os = "uefi")] verifier: Option<&mut dyn GateVerifier>,
        mut send: impl FnMut(&str) -> Result<(), &'static str>,
    ) -> Result<(), &'static str> {
        self.stats = Stats::default();
        let old = self.prefix.begin();
        let (session, count, hex) = match parse(line) {
            Ok(v) => v,
            Err(e) => return send(e),
        };
        let Some(workers) = panel::Workers::new(options.kernel) else {
            return send("ERROR mp");
        };
        let mut body = &file[64..];
        let embed =
            accel::Matrix::read_as(&mut body, net::VOCAB, net::D, options).with_workers(&workers);
        let norm = accel::floats(&body[..4 * net::D]);
        let routed = options.kernel.routed();
        if routed {
            self.trio.begin();
        }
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
        let mode = options.kernel as u8;
        let mut past = self.prefix.common(old, session, mode, &self.ids[..n]);
        if session != 0 {
            send(&alloc::format!("PREFIX {past}"))?;
        }
        #[cfg(target_os = "uefi")]
        let mut check = GateCheck {
            verifier,
            result: Ok(()),
        };
        // Matching inputs can share KV. The hidden state for the last
        // position is always recalculated, even for an identical prompt.
        let mut end = n;
        let mut verified_next = false;
        let mut ready = None;
        let mut runner = 0;
        for step in 0..count {
            let mut best = None;
            while past < end {
                let upto = (past + BATCH).min(end);
                let mut result = Ok(());
                let mut progress = |layer| {
                    if result.is_ok() {
                        out.clear();
                        write!(out, "PROGRESS {upto} {layer}").unwrap();
                        result = send(&out);
                    }
                };
                let decoding = past >= n && past + 1 == end;
                let eligible = !verified_next && step + 1 < count;
                let draft = if decoding && routed {
                    self.trio.propose(
                        self.net.head_input(),
                        embed,
                        &self.ids[..end],
                        runner,
                        eligible,
                    )
                } else if decoding && eligible && options.kernel == model::Kernel::PiTwin {
                    history::previous(&self.ids[..end])
                } else {
                    None
                };
                if verified_next || draft.is_some() {
                    // As on the Pi, a speculative row is never exposed until
                    // the full target distribution selected its input ID.
                    if let Some(candidate) = draft {
                        self.stats.proposed += 1;
                        self.net.advance_with(
                            file,
                            past,
                            &[self.ids[past], candidate],
                            false,
                            &mut progress,
                            |src, r, c| {
                                accel::Matrix::read_as(src, r, c, options).with_workers(&workers)
                            },
                            #[cfg(target_os = "uefi")]
                            &mut check,
                        );
                        if options.kernel.joint() {
                            let (first, extra) =
                                self.trio.pair(&mut self.net, embed, norm, candidate);
                            ready = extra;
                            best = Some(first);
                        } else {
                            best = self.net.predict(embed, norm, 0);
                        }
                        // On rejection the next real input overwrites the
                        // uncommitted KV before attention can see it.
                        verified_next = best.as_ref().map(|p| p.best) == draft;
                    } else {
                        self.stats.accepted += 1;
                        for layer in [6, 12, 18, 24] {
                            progress(layer);
                        }
                        best = if options.kernel.joint() {
                            self.net.accept_second();
                            ready.take()
                        } else {
                            self.net.predict(embed, norm, 1)
                        };
                        verified_next = false;
                    }
                } else {
                    best = self.net.advance_with(
                        file,
                        past,
                        &self.ids[past..upto],
                        upto == end,
                        progress,
                        |src, r, c| {
                            accel::Matrix::read_as(src, r, c, options).with_workers(&workers)
                        },
                        #[cfg(target_os = "uefi")]
                        &mut check,
                    );
                }
                #[cfg(target_os = "uefi")]
                check.result?;
                result?;
                past = upto;
            }
            let p = best.ok_or("prediction")?;
            if !p.score.is_finite() || !p.runner.is_finite() {
                return Err("numeric");
            }
            runner = p.second;
            self.stats.dispatches = workers.calls.get();
            self.stats.fallbacks = workers.failures.get();
            self.stats.avx = workers.vector_stats();
            if self.stats.avx.entered != self.stats.avx.restored {
                return send("ERROR vector state");
            }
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
                send("DONE eos")?;
                self.prefix.commit(session, mode, &self.ids[..n]);
                return Ok(());
            }
            if step + 1 < count {
                self.ids[end] = p.best;
                end += 1;
            }
        }
        send("DONE limit")?;
        self.prefix.commit(session, mode, &self.ids[..n]);
        Ok(())
    }
}

fn parse(line: &str) -> Result<(u64, usize, &str), &'static str> {
    let (count, hex) = line
        .strip_prefix(':')
        .and_then(|s| s.split_once(' '))
        .ok_or("ERROR frame")?;
    let (session, count) = prefix::parse(count).map_err(|_| "ERROR frame")?;
    if count.len() > 4 || !count.bytes().all(|b| b.is_ascii_digit()) {
        return Err("ERROR limit");
    }
    let n = count.parse().map_err(|_| "ERROR limit")?;
    if !(1..=CTX).contains(&n) {
        return Err("ERROR limit");
    }
    Ok((session, n, hex))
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

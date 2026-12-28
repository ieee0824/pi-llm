//! Shared guest code. All prompt processing and inference happen in the guest.
#![cfg_attr(target_os = "uefi", no_std)]

extern crate alloc;

use alloc::alloc::{alloc_zeroed, Layout};
use alloc::{boxed::Box, string::String};
use core::fmt::Write;

mod accel;
mod coder3;
#[path = "../../ja/sarashina/src/qwen/previous.rs"]
mod history;
#[cfg(test)]
mod host;
mod large;
pub mod layout;
mod lookahead;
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
#[path = "../../ja/sarashina/src/qwen/shape.rs"]
mod shape;
mod target;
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
    pub pool: panel::PoolStats,
    pub port: panel::Port,
    pub blocks: [usize; 3],
}

pub struct Engine {
    tokenizer: text::Tokenizer,
    ids: [usize; CTX],
    networks: target::Networks,
    pub stats: Stats,
    prefix: prefix::Prefix,
    trio: trio::Trio,
    guide: Option<Box<trio::Guide>>,
    draft_limit: u8,
    draft_percent: u8,
    port: panel::Port,
    report_port: bool,
}

/// SAFETY: all-zero bytes must be a valid, owned value of T.
unsafe fn zeroed_box<T>() -> Option<Box<T>> {
    let ptr = unsafe { alloc_zeroed(Layout::new::<T>()).cast::<T>() };
    if ptr.is_null() {
        None
    } else {
        Some(unsafe { Box::from_raw(ptr) })
    }
}

impl Engine {
    pub fn new() -> Option<Box<Self>> {
        // SAFETY: numeric arrays, counters, bools and Option<Box<T>> slots
        // (all-zero is None). The KV buffers are allocated on first use.
        unsafe { zeroed_box() }
    }

    /// Protocol model/algorithm switches revoke the previous input. The
    /// underlying KV storage will be overwritten before it is used again.
    pub fn forget(&mut self) {
        self.prefix.begin();
    }

    pub fn port(&mut self, port: Option<panel::Port>) {
        self.forget();
        self.port = port.unwrap_or_default();
        self.report_port = port.is_some();
    }

    // This override is scoped to a single connection. No uploaded code,
    // dimensions, or scores can enter the target through this setting.
    pub fn draft(&mut self, args: &str) -> bool {
        let Some((n, p)) = args.split_once(' ') else {
            return false;
        };
        let parse = |s: &str| {
            if s.starts_with('0') || !s.bytes().all(|b| b.is_ascii_digit()) {
                None
            } else {
                s.parse::<u8>().ok()
            }
        };
        let (Some(limit), Some(percent)) = (parse(n), parse(p)) else {
            return false;
        };
        if !(1..lookahead::ROWS).contains(&(limit as usize)) || !(1..=100).contains(&percent) {
            return false;
        }
        self.forget();
        self.draft_limit = limit;
        self.draft_percent = percent;
        true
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
        if options.kernel.for_format(options.format) != options.kernel {
            return send("ERROR kernel");
        }
        if file.len() != options.format.size() {
            return send("ERROR model");
        }
        let Some(mut target) = self.networks.select(options.format) else {
            return send("ERROR memory");
        };
        if self.report_port
            && (options.format != model::Format::QW41Coder3
                || !options.kernel.port_trial()
                || self.port == panel::Port::Expanded)
        {
            return send("ERROR port");
        }
        let Some(mut workers) = panel::Workers::new(options.kernel) else {
            return send(if options.kernel.pool().is_some() {
                "ERROR pool unavailable"
            } else {
                "ERROR mp"
            });
        };
        if self.report_port {
            workers.trial = Some(panel::Trial::new(self.port, false));
        }
        let width = options.format.width();
        let mut body = &file[64..];
        let embed =
            accel::Matrix::read_as(&mut body, net::VOCAB, width, options).with_workers(&workers);
        let norm = accel::floats(&body[..4 * width]);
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
        let mode = options.prefix_mode();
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
        let guided = options.format.is_large() && options.kernel.guided();
        let (limit, threshold) = if guided && self.draft_limit != 0 {
            (
                usize::from(self.draft_limit),
                f32::from(self.draft_percent) / 100.,
            )
        } else {
            (options.kernel.lookahead(), 0.55)
        };
        if guided && self.guide.as_ref().is_none_or(|g| g.width() != width) {
            self.guide = Some(trio::Guide::new(options.format).ok_or("memory")?);
        }
        let mut window = lookahead::Window::default();
        for step in 0..count {
            let mut best = None;
            while past < end {
                let upto = (past + BATCH).min(end);
                let mut result = Ok(());
                let mut progress = |layer| {
                    // RAM 1 has four milestones per batch, also replayed on
                    // verified hits. Deeper profiles still finish all layers.
                    if layer <= 24 && result.is_ok() {
                        out.clear();
                        write!(out, "PROGRESS {upto} {layer}").unwrap();
                        result = send(&out);
                    }
                };
                let decoding = past >= n && past + 1 == end;
                let eligible = !verified_next && step + 1 < count;
                let draft = if decoding && routed {
                    self.trio.propose(
                        target.draft_target().head_input(),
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
                        target.advance_with(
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
                                self.trio
                                    .pair(target.draft_target(), embed, norm, candidate);
                            ready = extra;
                            best = Some(first);
                        } else {
                            best = target.predict(embed, norm, 0);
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
                            target.draft_target().accept_second();
                            ready.take()
                        } else {
                            target.predict(embed, norm, 1)
                        };
                        verified_next = false;
                    }
                } else if let Some(verified) = window.take() {
                    // The normal protocol still exposes one position at a
                    // time. Only this committed prefix is visible to callers.
                    self.stats.accepted += 1;
                    for layer in [6, 12, 18, 24] {
                        progress(layer);
                    }
                    best = Some(verified);
                } else {
                    let mut batch = [0; lookahead::ROWS];
                    let mut guesses = 0;
                    if decoding && eligible && limit != 0 {
                        batch[0] = self.ids[past];
                        let capacity = limit.min(count - step - 1);
                        guesses = lookahead::copy(&self.ids[..end], &mut batch[1..=capacity]);
                        if guesses == 0 && guided {
                            if let Some(id) = self.guide.as_deref_mut().and_then(|g| {
                                g.candidate(target.head_row(window.row), embed, batch[0], threshold)
                            }) {
                                batch[1] = id;
                                guesses = 1;
                            }
                        }
                    }
                    window.reset();
                    let input = if guesses == 0 {
                        &self.ids[past..upto]
                    } else {
                        &batch[..=guesses]
                    };
                    best = target.advance_with(
                        file,
                        past,
                        input,
                        upto == end && guesses == 0,
                        progress,
                        |src, r, c| {
                            accel::Matrix::read_as(src, r, c, options).with_workers(&workers)
                        },
                        #[cfg(target_os = "uefi")]
                        &mut check,
                    );
                    if guesses > 0 {
                        #[cfg(target_os = "uefi")]
                        check.result?;
                        self.stats.proposed += guesses;
                        best = Some(window.score(&mut target, embed, norm, &batch[1..=guesses])?);
                    }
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
            self.stats.pool = workers.pool_stats();
            if let Some(trial) = workers.trial.as_ref() {
                self.stats.port = trial.port;
                self.stats.blocks = trial.snapshot();
                if self.stats.fallbacks != 0
                    || self.stats.avx.skipped != 0
                    || self.stats.avx.entered == 0
                {
                    return send("ERROR port avx2");
                }
            }
            if self.stats.pool.width != 0 && self.stats.fallbacks != 0 {
                return send("ERROR pool vector");
            }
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

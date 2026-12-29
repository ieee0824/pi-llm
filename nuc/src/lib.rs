//! Shared guest code. All prompt processing and inference happen in the guest.
#![cfg_attr(target_os = "uefi", no_std)]

extern crate alloc;

use alloc::alloc::{alloc_zeroed, Layout};
use alloc::{boxed::Box, string::String};
use core::fmt::Write;

mod accel;
pub mod attention;
mod aux;
mod coder3;
mod declaration;
#[path = "../../ja/sarashina/src/qwen/previous.rs"]
mod history;
#[cfg(test)]
mod host;
#[cfg(feature = "native-igpu")]
pub mod igpu;
mod large;
pub mod layout;
mod lookahead;
pub mod model;
pub mod panel;
#[path = "../../ja/sarashina/src/prefix.rs"]
mod prefix;
#[cfg(feature = "qwen4")]
pub mod qwen4;
mod rank_mask;
#[cfg(feature = "native-restart")]
pub mod restart;
#[cfg(all(target_arch = "x86_64", any(test, target_os = "uefi", nuc_gpu_lab)))]
pub mod swiglu;
#[cfg(target_arch = "x86_64")]
mod wide_exp;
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
#[cfg(all(target_os = "uefi", target_arch = "x86_64"))]
pub fn check_auxiliary() -> Result<String, &'static str> {
    let (heads, guards) = trio::extend::check_heads()?;
    Ok(alloc::format!(
        "HEADCHECK {heads} {} {guards}",
        heads * 1280
    ))
}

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
    gate: swiglu::Trial,
    result: Result<(), &'static str>,
}

#[derive(Default, Debug, Clone, Copy)]
pub struct Stats {
    #[cfg(target_os = "uefi")]
    pub profile: panel::Profile,
    pub proposed: usize,
    pub accepted: usize,
    pub dispatches: usize,
    pub fallbacks: usize,
    pub avx: panel::VectorStats,
    pub pool: panel::PoolStats,
    pub port: panel::Port,
    pub blocks: [usize; 4],
    pub checked: usize,
    attention: attention::State,
    #[cfg(any(target_os = "uefi", nuc_gpu_lab))]
    gate: swiglu::Report,
}

pub struct Engine {
    tokenizer: text::Tokenizer,
    ids: [usize; CTX],
    networks: target::Networks,
    pub stats: Stats,
    #[cfg(all(feature = "native-generate", target_os = "uefi"))]
    pub(crate) four: Option<Box<igpu::Four>>,
    #[cfg(all(feature = "host-gpu", not(target_os = "uefi")))]
    pub lab: Option<Box<panel::projection::Request>>,
    prefix: prefix::Prefix,
    trio: trio::Trio,
    guide: Option<Box<trio::Guide>>,
    draft_limit: u8,
    draft_percent: u8,
    draft_policy: trio::Policy,
    step_rule: trio::extend::Rule,
    aux: aux::Plan,
    port: panel::Port,
    report_port: bool,
    check_vnni: bool,
    #[cfg(target_os = "uefi")]
    pair_time: bool,
    attention: attention::State,
    #[cfg(target_os = "uefi")]
    gate: swiglu::Report,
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
        // A LOAD, SWAP or KERNEL command must not carry a Coder3-only
        // extension into another model. Keep explicit PORT comparisons.
        if port.is_none() && self.step_rule.enabled() {
            self.step_rule = Default::default();
            self.draft_policy = trio::Policy::CopyFirst;
            self.draft_limit = 0;
            self.draft_percent = 0;
        }
        self.aux = aux::Plan::default();
        self.port = port.unwrap_or_default();
        self.report_port = port.is_some();
        self.check_vnni = false;
        self.stats.checked = 0;
        self.attention = attention::State::default();
        self.stats.attention = self.attention;
        #[cfg(target_os = "uefi")]
        {
            self.pair_time = false;
            self.stats.profile = panel::Profile::default();
            self.gate = swiglu::Report::default();
            self.stats.gate = self.gate;
        }
    }

    pub fn aux(&mut self, name: &str) -> bool {
        if !self.report_port || self.port != panel::Port::Znext {
            return false;
        }
        let Some(plan) = aux::Plan::parse(name, !aux::MIX.is_empty()) else {
            return false;
        };
        self.forget();
        self.aux = plan;
        #[cfg(target_os = "uefi")]
        {
            self.stats.profile = panel::Profile::default();
        }
        true
    }

    #[cfg(target_os = "uefi")]
    pub fn delivery(&self) -> (bool, bool, bool) {
        (
            self.aux.pipelined(),
            self.aux.quick(),
            self.pair_time && self.aux.enabled(),
        )
    }

    #[cfg(target_os = "uefi")]
    pub fn aux_stats(&self) -> String {
        self.stats.profile.auxiliary(self.aux.bits())
    }

    #[cfg(target_os = "uefi")]
    pub fn pair_time(&mut self, enable: bool) -> bool {
        if enable && !(self.report_port && self.port.triples()) {
            return false;
        }
        self.pair_time = enable;
        self.stats.profile = panel::Profile::default();
        true
    }

    #[cfg(target_os = "uefi")]
    pub fn swiglu(&mut self, name: &str) -> bool {
        let Some(setting) = swiglu::Report::select(name).filter(|_| self.report_port) else {
            return false;
        };
        self.forget();
        self.gate = setting;
        self.stats.gate = setting;
        true
    }

    #[cfg(any(target_os = "uefi", nuc_gpu_lab))]
    pub fn gate_stats(&self) -> String {
        self.stats.gate.describe()
    }

    /// Requires a PORT explicitly selected for this 3B model.
    pub fn attention(&mut self, name: &str) -> bool {
        let Some(state) = attention::State::select(name).filter(|_| self.report_port) else {
            return false;
        };
        self.forget();
        self.attention = state;
        self.stats.attention = state;
        true
    }

    pub fn attention_stats(&self) -> String {
        self.stats.attention.report()
    }

    pub fn shadow(&mut self, on: bool) -> bool {
        if !self.report_port || !self.port.vnni() {
            return false;
        }
        self.forget();
        self.check_vnni = on;
        self.stats.checked = 0;
        true
    }

    pub fn active_port(&self) -> panel::Port {
        self.port
    }

    // This override is scoped to a single connection. No uploaded code,
    // dimensions, or scores can enter the target through this setting.
    #[cfg(test)]
    fn draft(&mut self, args: &str) -> bool {
        self.draft_for(args, model::Format::QW41Coder3)
    }

    pub fn draft_for(&mut self, args: &str, format: model::Format) -> bool {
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
        let (p, mode) = p.split_once(' ').map_or((p, None), |(v, m)| (v, Some(m)));
        let (Some(limit), Some(percent)) = (parse(n), parse(p)) else {
            return false;
        };
        if !(1..lookahead::ROWS).contains(&(limit as usize)) || !(1..=100).contains(&percent) {
            return false;
        }
        let (policy, rule) = if let Some(policy) = trio::Policy::parse(mode, limit, percent) {
            (policy, trio::extend::Rule::default())
        } else if let Some(rule) = mode.and_then(|s| trio::extend::Rule::parse(s, limit)) {
            if format != model::Format::QW41Coder3 || !rule.available() {
                return false;
            }
            (trio::Policy::Prefer, rule)
        } else {
            return false;
        };
        self.forget();
        // AUX belongs to one explicit DRAFT profile. Reconfiguring a
        // session must not keep flags from an earlier experiment.
        self.aux = aux::Plan::default();
        self.step_rule = rule;
        self.draft_policy = policy;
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
        #[cfg(target_os = "uefi")]
        let profile = self
            .pair_time
            .then(|| panel::Profile::new(unsafe { panel::timestamp() }));
        #[cfg(all(feature = "native-generate", target_os = "uefi"))]
        if let Some(device) = &self.four {
            device.begin();
        }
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
        if self.aux.enabled()
            && (options.format != model::Format::QW41Coder3
                || options.kernel != model::Kernel::PiBlockGuidePool4
                || self.port != panel::Port::Znext
                || !self.report_port
                || self.draft_policy != trio::Policy::Prefer
                || (self.aux.gqa().is_some() && !self.attention.soft())
                || !self.step_rule.enabled())
        {
            return send("ERROR aux configuration");
        }
        if let target::Target::Coder3(net) = &mut target {
            *net.attention() = self.attention;
        } else if self.attention.enabled() {
            return send("ERROR attention profile");
        }
        let Some(mut workers) = panel::Workers::new(options.kernel) else {
            return send(if options.kernel.pool().is_some() {
                "ERROR pool unavailable"
            } else {
                "ERROR mp"
            });
        };
        #[cfg(all(feature = "native-generate", target_os = "uefi"))]
        if let Some(device) = self.four.as_deref() {
            if options.format != model::Format::QW41Coder3
                || options.kernel != model::Kernel::PiBlockGuidePool4
                || self.port != panel::Port::Zswap
                || !self.report_port
                || self.check_vnni
                || !device.matches(file)
            {
                return send("ERROR four-configuration");
            }
            workers.four = Some(device.clone());
        }
        #[cfg(target_os = "uefi")]
        {
            workers.profile = profile.map(core::cell::RefCell::new);
            workers.aux = self.aux;
        }
        if self.report_port {
            let mut trial = panel::Trial::new(self.port, false);
            trial.shadow = self.check_vnni;
            trial.batch_finish = self.aux.batch();
            workers.trial = Some(trial);
        }
        #[cfg(all(feature = "host-gpu", not(target_os = "uefi"), not(nuc_gpu_lab)))]
        if let Some(lab) = self.lab.as_deref() {
            if options.format != model::Format::QW41Coder3
                || options.kernel != model::Kernel::Pi
                || self.report_port
            {
                return send("ERROR reference lab configuration");
            }
            workers.offload = Some(lab.clone());
        }
        #[cfg(nuc_gpu_lab)]
        if let Some(lab) = self.lab.as_deref() {
            if options.format != model::Format::QW41Coder3
                || options.kernel != model::Kernel::PiBlockGuidePool4
                || self.port != panel::Port::Zswap
                || !self.report_port
                || !panel::wide_available()
            {
                return send("ERROR lab configuration");
            }
            workers.offload = Some(lab.clone());
            workers.gate = Some(core::cell::RefCell::new(
                swiglu::Trial::start(swiglu::Report::select("wide").ok_or("lab wide")?)
                    .ok_or("lab gate")?,
            ));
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
            gate: swiglu::Trial::start(self.gate).ok_or("memory")?,
            result: Ok(()),
        };
        // Matching inputs can share KV. The hidden state for the last
        // position is always recalculated, even for an identical prompt.
        let mut end = n;
        let mut verified_next = false;
        let mut ready = None;
        let mut runner = 0;
        let guided = options.format.is_large() && options.kernel.guided();
        let policy = if guided {
            self.draft_policy
        } else {
            trio::Policy::CopyFirst
        };
        let (limit, threshold) = if guided && self.draft_limit != 0 {
            (
                usize::from(self.draft_limit),
                f32::from(self.draft_percent) / 100.,
            )
        } else {
            (options.kernel.lookahead(), 0.55)
        };
        let declaration = if self.aux.declaration() {
            declaration::Declaration::find(&self.ids[..n])
        } else {
            None
        };
        let mut override_head = if self.aux.head() || self.aux.mixed() {
            Some(trio::alternate(self.aux, self.check_vnni).ok_or("aux guide")?)
        } else {
            None
        };
        if guided
            && override_head.is_none()
            && self.guide.as_ref().is_none_or(|g| g.width() != width)
        {
            self.guide = Some(trio::Guide::new(options.format).ok_or("memory")?);
        }
        let mut extension = if guided {
            self.step_rule.prepare(
                options.format,
                self.aux.head(),
                self.check_vnni,
                self.aux.second(),
            )?
        } else {
            None
        };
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
                    if decoding && eligible && limit != 0 && policy != trio::Policy::Single {
                        batch[0] = self.ids[past];
                        let capacity = limit.min(count - step - 1);
                        let prefix = &self.ids[..end];
                        if policy == trio::Policy::CopyFirst {
                            guesses = lookahead::copy(prefix, &mut batch[1..=capacity]);
                        }
                        if guesses == 0 && guided {
                            let last = target.head_row(window.row);
                            let mut confidence = 0.;
                            #[cfg(target_os = "uefi")]
                            let aux_start = workers.aux_start();
                            let proposal = if let Some(h) = override_head.as_mut() {
                                let result = h.primary(last, embed, batch[0]);
                                if h.failed() {
                                    return send("ERROR aux head");
                                }
                                result.filter(|v| v.1 >= threshold)
                            } else {
                                self.guide.as_deref_mut().and_then(|g| {
                                    g.candidate(last, embed, prefix, threshold, policy)
                                })
                            };
                            if let Some((id, score)) = proposal {
                                batch[1] = id;
                                confidence = score;
                                guesses = 1;
                            } else if policy == trio::Policy::Prefer {
                                guesses = lookahead::copy(prefix, &mut batch[1..=1]);
                            }
                            if guesses == 1 {
                                if let Some(extra) = extension.as_mut() {
                                    guesses = extra.extend(
                                        last,
                                        embed,
                                        batch[0],
                                        confidence,
                                        &mut batch[1..=capacity],
                                    );
                                    if extra.failed() {
                                        return send("ERROR aux extra");
                                    }
                                }
                            }
                            if let Some(t) = &declaration {
                                if let Some(len) = t.suggest(&prefix[n..], &mut batch[1..=capacity])
                                {
                                    guesses = len;
                                }
                            }
                            #[cfg(target_os = "uefi")]
                            if aux_start.is_some() {
                                workers.aux_end(0, aux_start);
                                let mut profile = workers.profile.as_ref().unwrap().borrow_mut();
                                profile.heads =
                                    override_head.as_ref().map_or(0, trio::extend::Head::guards)
                                        + extension
                                            .as_ref()
                                            .map_or(0, trio::extend::Extension::guards);
                                // Audit all proposed IDs and the first step's f32 score,
                                // including guesses later rejected by the full model.
                                for word in [confidence.to_bits() as u64, guesses as u64]
                                    .into_iter()
                                    .chain(batch[1..1 + guesses].iter().map(|v| *v as u64))
                                {
                                    profile.signature = profile
                                        .signature
                                        .rotate_left(9)
                                        .wrapping_add(word)
                                        .wrapping_mul(0x9e3779b185ebca87);
                                }
                            }
                        }
                    }
                    window.reset();
                    let input = if guesses == 0 {
                        &self.ids[past..upto]
                    } else {
                        &batch[..=guesses]
                    };
                    // In an AUX comparison all decode widths, including
                    // one, take the same measured rank path. Do not defer a
                    // prompt chunk: its last row need not be row zero.
                    let deferred = guesses > 0 || (self.aux.enabled() && decoding);
                    best = target.advance_with(
                        file,
                        past,
                        input,
                        upto == end && !deferred,
                        progress,
                        |src, r, c| {
                            accel::Matrix::read_as(src, r, c, options).with_workers(&workers)
                        },
                        #[cfg(target_os = "uefi")]
                        &mut check,
                    );
                    #[cfg(target_os = "uefi")]
                    if embed.aux_failed() {
                        self.forget();
                        return send("ERROR aux matrix");
                    }
                    #[cfg(target_os = "uefi")]
                    if self.gate.enabled() {
                        self.stats.gate = check.gate.report;
                        if self.stats.gate.failed {
                            return send("ERROR swiglu check");
                        }
                    }
                    if self.attention.enabled() {
                        // The 3B profile uses this path for prefill, single steps
                        // and every speculative batch. Never score stale rows.
                        let target::Target::Coder3(net) = &mut target else {
                            return send("ERROR attention profile");
                        };
                        self.stats.attention = *net.attention();
                        if self.stats.attention.failed {
                            return send("ERROR attention check");
                        }
                    }
                    if deferred {
                        #[cfg(target_os = "uefi")]
                        check.result?;
                        self.stats.proposed += guesses;
                        #[cfg(all(feature = "native-generate", target_os = "uefi"))]
                        if let Some(device) = &workers.four {
                            device.expect(guesses + 1);
                        }
                        let prediction = window.score(
                            &mut target,
                            embed,
                            norm,
                            &batch[1..1 + guesses],
                            |scores| {
                                #[cfg(target_os = "uefi")]
                                let start = workers.aux_start();
                                let result = if self.aux.rank() {
                                    let fast = rank_mask::select(scores);
                                    if self.check_vnni {
                                        let old = net::Prediction::reference(scores);
                                        if fast.best != old.best
                                            || fast.second != old.second
                                            || fast.score.to_bits() != old.score.to_bits()
                                            || fast.runner.to_bits() != old.runner.to_bits()
                                        {
                                            workers.failures.set(1);
                                        }
                                    }
                                    fast
                                } else {
                                    net::Prediction::reference(scores)
                                };
                                #[cfg(target_os = "uefi")]
                                workers.aux_end(2, start);
                                result
                            },
                        );
                        #[cfg(all(feature = "native-generate", target_os = "uefi"))]
                        if let Some(device) = &workers.four {
                            if let Some(reason) = device.error() {
                                return send(&alloc::format!("ERROR {reason}"));
                            }
                        }
                        #[cfg(target_os = "uefi")]
                        if embed.aux_failed() {
                            self.forget();
                            return send("ERROR aux score");
                        }
                        best = Some(prediction?);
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
            #[cfg(nuc_gpu_lab)]
            if let Some(gate) = &workers.gate {
                self.stats.gate = gate.borrow().report;
                if !self.stats.gate.enabled() || self.stats.gate.failed {
                    return send("ERROR lab gate");
                }
            }
            #[cfg(all(feature = "host-gpu", not(target_os = "uefi")))]
            if workers.offload.is_some() && workers.failures.get() != 0 {
                return send("ERROR gpu");
            }
            self.stats.dispatches = workers.calls.get();
            self.stats.fallbacks = workers.failures.get();
            self.stats.avx = workers.vector_stats();
            self.stats.pool = workers.pool_stats();
            if let Some(trial) = workers.trial.as_ref() {
                self.stats.port = trial.port;
                self.stats.blocks = trial.snapshot();
                if trial.shadow {
                    use core::sync::atomic::Ordering;
                    self.stats.checked = trial.checked.load(Ordering::Relaxed);
                    if self.stats.checked == 0 || trial.mismatches.load(Ordering::Relaxed) != 0 {
                        self.forget();
                        return send("ERROR shadow");
                    }
                }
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
            #[cfg(all(feature = "native-generate", target_os = "uefi"))]
            if let Some(device) = &workers.four {
                device.emitted();
            }
            #[cfg(target_os = "uefi")]
            if let Some(report) = &workers.profile {
                let now = unsafe { panel::timestamp() };
                let mut p = report.borrow_mut();
                p.emitted(now);
                self.stats.profile = *p;
            }
            #[cfg(target_os = "uefi")]
            let sending = workers.aux_start();
            send(&out)?;
            #[cfg(target_os = "uefi")]
            if !eos && step + 1 < count {
                workers.aux_end(3, sending);
            }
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

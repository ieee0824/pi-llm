//! RAM-only, stop-and-wait model replacement for an isolated Ethernet cable.
//! A CRC detects mistakes, not a malicious peer. Never run uploaded code.
use crate::io::{Deadline, Link};
use crate::{memory::Pages, Check};
use alloc::{format, string::String};
use pillm_nuc::model::{crc32, Format, Kernel, Options};
use pillm_nuc::{panel::Port, Engine};
use uefi::boot::AllocateType;

const CHUNK: usize = 4 << 20;

struct Model {
    pages: Pages,
    panels: Option<(usize, Pages)>,
    format: Format,
    crc: u32,
}

impl Model {
    fn select(&mut self, kernel: Kernel, port: Port) -> Check<&[u8]> {
        if !kernel.uses_panels() {
            return Ok(self.pages.bytes());
        }
        let lanes = port.lanes(kernel);
        if self
            .panels
            .as_ref()
            .is_none_or(|(layout, _)| *layout != lanes)
        {
            // The original file is immutable. Reuse one model-sized
            // allocation when comparing four-, eight- and sixteen-row layouts.
            let mut prepared = match self.panels.take() {
                Some((_, pages)) => pages,
                None => Pages::new(AllocateType::AnyPages, self.format.size())?,
            };
            pillm_nuc::panel::prepare_layout(
                self.format,
                self.pages.bytes(),
                prepared.bytes(),
                lanes,
            )?;
            self.panels = Some((lanes, prepared));
        }
        Ok(self.panels.as_mut().unwrap().1.bytes())
    }
}

#[derive(Default)]
pub struct Store {
    #[cfg(feature = "qwen4")]
    pub(crate) q4: crate::qwen4_efi::Session,
    current: Option<Model>,
    previous: Option<Model>,
    kernel: Kernel,
    early: usize,
    delivered: usize,
    sending: u64,
    deferred_ack: u64,
}

impl Store {
    #[cfg(feature = "native-generate")]
    pub(crate) fn four_model(&self) -> bool {
        self.previous.is_none()
            && self
                .current
                .as_ref()
                .is_some_and(|m| m.format == Format::QW41Coder3 && m.crc == 0x1ef3_77ed)
    }

    #[cfg(feature = "native-generate")]
    pub(crate) fn four_head(&mut self, packed: bool) -> Option<&[u8]> {
        if !self.four_model() || self.kernel != Kernel::PiBlockGuidePool4 {
            return None;
        }
        let model = self.current.as_mut()?;
        let (16, layout) = model.panels.as_mut()? else {
            return None;
        };
        let file = if packed {
            layout.bytes()
        } else {
            model.pages.bytes()
        };
        file.get(64..64 + 151936 * 1280)
    }
    #[cfg(feature = "native-restart")]
    // No legacy models in either slot. A Q4 session uses only RAM and
    // admits a signed reset between complete commands on the same BSP.
    pub(crate) fn empty(&self) -> bool {
        self.current.is_none() && self.previous.is_none()
    }
    fn status(&self, link: &mut impl Link) -> Check<()> {
        let kernel = self
            .current
            .as_ref()
            .map_or(self.kernel, |m| self.kernel.for_format(m.format))
            .name();
        match &self.current {
            None => link.send(&format!("MODEL none {kernel}")),
            Some(m) => link.send(&format!(
                "MODEL {} {} {:08x} {kernel}",
                m.format.name(),
                m.format.size(),
                m.crc
            )),
        }
    }

    fn load(&mut self, link: &mut impl Link, args: &str) -> Check<()> {
        let Some((size, crc)) = args.split_once(' ') else {
            return link.send("ERROR load");
        };
        let Some(format) = size.parse().ok().and_then(Format::from_size) else {
            return link.send("ERROR length");
        };
        let Ok(expected) = u32::from_str_radix(crc, 16) else {
            return link.send("ERROR checksum");
        };
        if crc.len() != 8 || !crc.bytes().all(|c| c.is_ascii_hexdigit()) {
            return link.send("ERROR checksum");
        }
        // The candidate owns a separate allocation until *all* checks pass.
        let Ok(mut pages) = Pages::new(AllocateType::AnyPages, format.size()) else {
            return link.send("ERROR memory");
        };
        link.send(&format!("SEND {} {expected:08x}", format.size()))?;
        let mut actual = 0;
        let mut received = 0;
        for chunk in pages.bytes().chunks_mut(CHUNK) {
            let deadline = Deadline::new(60)?;
            let mut offset = 0;
            while offset < chunk.len() {
                let n = link.read(&mut chunk[offset..], &deadline)?;
                if n == 0 {
                    return Err("short upload");
                }
                offset += n;
            }
            actual = crc32(actual, chunk);
            received += chunk.len();
            link.send(&format!("RECEIVED {received}"))?;
        }
        if actual != expected {
            return link.send("ERROR crc");
        }
        if let Err(reason) = format.validate(pages.bytes()) {
            return link.send(&format!("ERROR {reason}"));
        }
        self.previous = self.current.replace(Model {
            pages,
            panels: None,
            format,
            crc: actual,
        });
        link.send(&format!("LOADED {} {received} {actual:08x}", format.name()))
    }

    pub fn command(&mut self, link: &mut impl Link, engine: &mut Engine, s: &str) -> Check<()> {
        match s {
            "CAPS" => link.send("RAM 1"),
            "REUSE" => {
                engine.forget();
                link.send("REUSE 1")
            }
            "STATUS" => self.status(link),
            _ if s.starts_with("DRAFT ") => {
                if self.kernel.guided()
                    && self.current.as_ref().is_some_and(|m| {
                        m.format.is_large()
                            && self.kernel.for_format(m.format).guided()
                            && engine.draft_for(&s[6..], m.format)
                    })
                {
                    link.send(s)
                } else {
                    link.send("ERROR draft")
                }
            }
            _ if s.starts_with("PORT ") => {
                let Some(port) = Port::parse(&s[5..]) else {
                    return link.send("ERROR port");
                };
                if port == Port::Expanded
                    || !self.kernel.port_trial()
                    || !self
                        .current
                        .as_ref()
                        .is_some_and(|m| m.format == Format::QW41Coder3)
                {
                    return link.send("ERROR port");
                }
                if port.vbmi() && !pillm_nuc::panel::vbmi_supported() {
                    return link.send("ERROR vbmi unavailable");
                }
                if port.vnni() && !pillm_nuc::panel::vnni_supported() {
                    return link.send("ERROR vnni unavailable");
                }
                if self
                    .current
                    .as_mut()
                    .unwrap()
                    .select(self.kernel, port)
                    .is_err()
                {
                    return link.send("ERROR memory");
                }
                engine.port(Some(port));
                link.send(s)
            }
            _ if s.starts_with("SWIGLU ") => {
                if engine.swiglu(&s[7..]) {
                    link.send(s)
                } else {
                    link.send("ERROR swiglu")
                }
            }
            "GLUSTATS" => link.send(&engine.gate_stats()),
            _ if s.starts_with("GLUMICRO ") => match pillm_nuc::swiglu::bench(&s[9..]) {
                Ok(result) => link.send(&result),
                Err(reason) => link.send(reason),
            },
            _ if s.starts_with("ATTENTION ") => {
                if engine.attention(&s[10..]) {
                    link.send(s)
                } else {
                    link.send("ERROR attention")
                }
            }
            "ATTNSTATS" => link.send(&engine.attention_stats()),
            _ if s.starts_with("ATTNMICRO ") => match pillm_nuc::attention::bench(&s[10..]) {
                Ok(result) => link.send(&result),
                Err(reason) => link.send(reason),
            },
            "SHADOW on" | "SHADOW off" => {
                if engine.shadow(s == "SHADOW on") {
                    link.send(s)
                } else {
                    link.send("ERROR shadow")
                }
            }
            "SHADOWSTATS" => link.send(&format!("CHECKED {}", engine.stats.checked)),
            "PAIRTIME on" | "PAIRTIME off" => {
                if engine.pair_time(s == "PAIRTIME on") {
                    link.send(s)
                } else {
                    link.send("ERROR pair time")
                }
            }
            "PAIRSTATS" => link.send(&engine.stats.profile.report()),
            "GQASTATS" => link.send(&engine.stats.profile.attention()),
            _ if s.starts_with("GQACHECK ") => match pillm_nuc::attention::pair_check(&s[9..]) {
                Ok(result) => link.send(&result),
                Err(reason) => link.send(reason),
            },
            "PORTSTATS" => {
                let s = &engine.stats;
                let [one, two, three, four] = s.blocks;
                if s.port.triples() {
                    link.send(&format!(
                        "PORTS {} {one} {two} {three} {four}",
                        s.port.name()
                    ))
                } else {
                    link.send(&format!("PORTS {} {one} {two} {four}", s.port.name()))
                }
            }
            "ISA" => link.send(&pillm_nuc::panel::micro::capabilities()),
            "HEADCHECK" => match pillm_nuc::check_auxiliary() {
                Ok(result) => link.send(&result),
                Err(reason) => link.send(reason),
            },
            "INPUTCHECK" => match pillm_nuc::panel::micro::conversion_check() {
                Ok(result) => link.send(&result),
                Err(reason) => link.send(reason),
            },
            "AUXSTATS" => link.send(&engine.aux_stats()),
            "TXSTATS" => link.send(&format!(
                "TXSTATS {} {} {} {}",
                self.early, self.delivered, self.sending, self.deferred_ack
            )),
            "TXCHECK" => {
                let a = link.token("TX first", true, false)?;
                let b = link.token("TX second", true, true)?;
                link.send(&format!("TX done {} {}", a as u8, b as u8))
            }
            _ if s.starts_with("AUX ") => {
                if self.kernel == Kernel::PiBlockGuidePool4
                    && self
                        .current
                        .as_ref()
                        .is_some_and(|m| m.format == Format::QW41Coder3)
                    && engine.aux(&s[4..])
                {
                    link.send(s)
                } else {
                    link.send("ERROR aux")
                }
            }
            "VSTATE" => match pillm_nuc::panel::micro::state() {
                Ok(result) => link.send(&result),
                Err(reason) => link.send(reason),
            },
            "CLOCK" => link.send(&pillm_nuc::panel::micro::clock()),
            "TOPO" => match pillm_nuc::panel::micro::topology() {
                Ok(result) => link.send(&result),
                Err(reason) => link.send(reason),
            },
            _ if s.starts_with("CONTEND ") => match pillm_nuc::panel::micro::contend(&s[8..]) {
                Ok(result) => link.send(&result),
                Err(reason) => link.send(reason),
            },
            "FFNCHECK" => match pillm_nuc::panel::micro::ffn_check() {
                Ok(result) => link.send(&result),
                Err(reason) => link.send(reason),
            },
            "PAIRCHECK" => match pillm_nuc::panel::micro::pair_check() {
                Ok(result) => link.send(&result),
                Err(reason) => link.send(reason),
            },
            "VNNICHECK" => match pillm_nuc::panel::micro::vnni_check() {
                Ok(result) => link.send(&result),
                Err(reason) => link.send(reason),
            },
            "MICROCHECK" => match pillm_nuc::panel::micro::check() {
                Ok(result) => link.send(&result),
                Err(reason) => link.send(reason),
            },
            _ if s.starts_with("MICRO ") => match pillm_nuc::panel::micro::bench(&s[6..]) {
                Ok(result) => link.send(&result),
                Err(reason) => link.send(reason),
            },
            "POOLCHECK" => match pillm_nuc::panel::probe() {
                Ok(()) => link.send("POOL OK"),
                Err(e) => link.send(e),
            },
            "PSTATS" => {
                let s = &engine.stats.pool;
                link.send(&format!(
                    "POOL {} {} {} {} {} {} {}",
                    s.width, s.rows[0], s.rows[1], s.rows[2], s.rows[3], s.bsp_calls, s.overlap
                ))
            }
            "VSTATS" => {
                let v = &engine.stats.avx;
                link.send(&format!(
                    "AVX2 {} {} {} {} {}",
                    v.entered, v.changed, v.restored, v.skipped, v.rows
                ))
            }
            "STATS" => {
                let s = &engine.stats;
                link.send(&format!(
                    "STATS {} {} {} {}",
                    s.proposed, s.accepted, s.dispatches, s.fallbacks
                ))
            }
            "SWAP" => {
                if self.previous.is_none() {
                    return link.send("ERROR previous");
                }
                engine.port(None);
                core::mem::swap(&mut self.current, &mut self.previous);
                self.status(link)
            }
            "DETACH" => {
                link.send("DETACHED")?;
                Err("detached")
            }
            _ if s.starts_with("LOAD ") => {
                engine.port(None);
                self.load(link, &s[5..])
            }
            _ if s.starts_with("KERNEL ") => {
                let Some(k) = Kernel::parse(&s[7..]) else {
                    return link.send("ERROR kernel");
                };
                if let Some(m) = self.current.as_mut() {
                    if k.for_format(m.format) != k {
                        return link.send("ERROR kernel");
                    }
                    if m.select(k, Port::Stock).is_err() {
                        return link.send("ERROR memory");
                    }
                }
                engine.port(None);
                self.kernel = k;
                link.send(&format!("KERNEL {}", k.name()))
            }
            _ => match &mut self.current {
                Some(m) => {
                    let format = m.format;
                    let kernel = self.kernel.for_format(format);
                    let Ok(bytes) = m.select(kernel, engine.active_port()) else {
                        return link.send("ERROR memory");
                    };
                    self.early = 0;
                    self.delivered = 0;
                    self.sending = 0;
                    self.deferred_ack = 0;
                    let before = link.pending_ticks();
                    let (pipeline, quick, measure) = engine.delivery();
                    let mut pending = String::new();
                    let mut reports = 0;
                    engine.answer(bytes, s, Options { format, kernel }, None, |msg| {
                        if !kernel.stream() {
                            return link.send(msg);
                        }
                        // Batch the four short lines, not the tokens. Keep
                        // pumping TCP at least once per prefill batch.
                        if msg.starts_with("PROGRESS ") {
                            if reports == 4 {
                                link.send(&pending)?;
                                pending.clear();
                                reports = 0;
                            }
                            if reports != 0 {
                                pending.push('\n');
                            }
                            pending.push_str(msg);
                            reports += 1;
                            return Ok(());
                        }
                        if reports != 0 {
                            pending.push('\n');
                            pending.push_str(msg);
                        }
                        let payload = if reports == 0 { msg } else { &pending };
                        let is_piece = msg.starts_with("TOKEN ");
                        let timed = measure && (is_piece || msg.starts_with("DONE "));
                        // SAFETY: x64 BSP only. This *also* includes the final
                        // token, the last outstanding ACK and the DONE line.
                        let start = if timed {
                            unsafe { core::arch::x86_64::_rdtsc() }
                        } else {
                            0
                        };
                        if is_piece && (pipeline || quick) {
                            self.early += usize::from(link.token(payload, pipeline, quick)?);
                        } else {
                            link.send(payload)?;
                        }
                        if timed {
                            self.delivered += 1;
                            self.sending +=
                                unsafe { core::arch::x86_64::_rdtsc() }.wrapping_sub(start);
                            self.deferred_ack = link.pending_ticks().wrapping_sub(before);
                        }
                        pending.clear();
                        reports = 0;
                        Ok(())
                    })
                }
                None => link.send("ERROR model"),
            },
        }
    }
}

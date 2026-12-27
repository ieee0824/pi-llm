//! RAM-only, stop-and-wait model replacement for an isolated Ethernet cable.
//! A CRC detects mistakes, not a malicious peer. Never run uploaded code.
use crate::io::{Deadline, Link};
use crate::{memory::Pages, Check};
use alloc::format;
use pillm_nuc::model::{crc32, Format, Kernel, Options};
use pillm_nuc::Engine;
use uefi::boot::AllocateType;

const CHUNK: usize = 4 << 20;

struct Model {
    pages: Pages,
    panels: Option<Pages>,
    format: Format,
    crc: u32,
}

impl Model {
    fn select(&mut self, kernel: Kernel) -> Check<&[u8]> {
        if !kernel.uses_panels() {
            return Ok(self.pages.bytes());
        }
        if self.panels.is_none() {
            let mut prepared = Pages::new(AllocateType::AnyPages, self.format.size())?;
            pillm_nuc::panel::prepare(self.format, self.pages.bytes(), prepared.bytes())?;
            self.panels = Some(prepared);
        }
        Ok(self.panels.as_mut().unwrap().bytes())
    }
}

#[derive(Default)]
pub struct Store {
    current: Option<Model>,
    previous: Option<Model>,
    kernel: Kernel,
}

impl Store {
    fn status(&self, link: &mut impl Link) -> Check<()> {
        let kernel = self.kernel.name();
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
                engine.forget();
                core::mem::swap(&mut self.current, &mut self.previous);
                self.status(link)
            }
            "DETACH" => {
                link.send("DETACHED")?;
                Err("detached")
            }
            _ if s.starts_with("LOAD ") => {
                engine.forget();
                self.load(link, &s[5..])
            }
            _ if s.starts_with("KERNEL ") => {
                let Some(k) = Kernel::parse(&s[7..]) else {
                    return link.send("ERROR kernel");
                };
                if let Some(m) = self.current.as_mut() {
                    if m.select(k).is_err() {
                        return link.send("ERROR memory");
                    }
                }
                engine.forget();
                self.kernel = k;
                link.send(&format!("KERNEL {}", k.name()))
            }
            _ => match &mut self.current {
                Some(m) => {
                    let format = m.format;
                    let Ok(bytes) = m.select(self.kernel) else {
                        return link.send("ERROR memory");
                    };
                    engine.answer(
                        bytes,
                        s,
                        Options {
                            format,
                            kernel: self.kernel,
                        },
                        None,
                        |msg| link.send(msg),
                    )
                }
                None => link.send("ERROR model"),
            },
        }
    }
}

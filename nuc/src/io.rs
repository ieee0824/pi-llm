use crate::Check;
use alloc::vec;
use core::time::Duration;
use pillm_nuc::{Engine, MAX_LINE};
use uefi::proto::console::serial::Serial;
use uefi::{boot, Status};

pub use crate::transport::{Deadline, Link};

impl Link for Serial {
    fn read(&mut self, buf: &mut [u8], deadline: &Deadline) -> Check<usize> {
        loop {
            deadline.check()?;
            match Serial::read(self, &mut buf[..1]) {
                Ok(()) => return Ok(1),
                Err(e) if e.status() == Status::TIMEOUT => boot::stall(Duration::from_millis(1)),
                Err(_) => return Err("serial read"),
            }
        }
    }
    fn send(&mut self, line: &str) -> Check<()> {
        self.write_exact(line.as_bytes())
            .and_then(|_| self.write_exact(b"\n"))
            .map_err(|_| "serial write")
    }
}

pub enum Task<'a> {
    Info(&'a str),
    Model(&'a [u8]),
    Ram(&'a str, crate::transfer::Store),
}

pub fn network(
    config: &str,
    mut task: Task<'_>,
    verifier: &mut Option<crate::audit::Live>,
) -> Check<()> {
    let ram = matches!(task, Task::Ram(..));
    #[cfg(feature = "native-session")]
    let mut lab = pillm_nuc::igpu::Lab::default();
    #[cfg(feature = "native-restart")]
    let dedicated = ram
        && config
            .split_ascii_whitespace()
            .eq(["10.0.2.15", "10.0.2.100", "24041"]);
    loop {
        #[cfg(feature = "native-restart")]
        let mut reset = None;
        let result = crate::ethernet::run(
            config,
            ram,
            |link| {
                serve_inner(
                    link,
                    &mut task,
                    verifier,
                    #[cfg(feature = "native-session")]
                    &mut lab,
                    #[cfg(feature = "native-restart")]
                    dedicated.then_some(&mut reset),
                )
            },
            || {
                #[cfg(feature = "native-session")]
                if pillm_nuc::igpu::can_resume() {
                    return false;
                }
                #[cfg(feature = "native-ring")]
                {
                    pillm_nuc::igpu::power_off_only()
                }
                #[cfg(not(feature = "native-ring"))]
                {
                    false
                }
            },
        );
        // TCP reply has drained and the SNP lease has been released.
        // Keep the lab (including all DMA allocations) live until reset.
        #[cfg(feature = "native-restart")]
        if let (Ok(()), Some(permit)) = (result, reset) {
            crate::restart_efi::cold(permit);
        }
        // Keep an already-verified resident lab reachable if the host was
        // away longer than one connection window. QUIT still ends the lab.
        #[cfg(feature = "native-session")]
        if result == Err("timeout") && pillm_nuc::igpu::can_resume() {
            continue;
        }
        #[cfg(feature = "qwen4")]
        if result == Err("timeout") && matches!(&task, Task::Ram(_, s) if s.q4.active()) {
            // Preserve verified pages while waiting for the paired client.
            // Each connect, frame and individual read still has a deadline.
            continue;
        }
        return result;
    }
}

pub fn serve(
    link: &mut impl Link,
    task: &mut Task<'_>,
    verifier: &mut Option<crate::audit::Live>,
) -> Check<()> {
    serve_inner(
        link,
        task,
        verifier,
        #[cfg(feature = "native-session")]
        &mut pillm_nuc::igpu::Lab::default(),
        #[cfg(feature = "native-restart")]
        None,
    )
}

fn serve_inner(
    link: &mut impl Link,
    task: &mut Task<'_>,
    verifier: &mut Option<crate::audit::Live>,
    #[cfg(feature = "native-session")] lab: &mut pillm_nuc::igpu::Lab,
    #[cfg(feature = "native-restart")] mut reset: Option<&mut Option<pillm_nuc::restart::Permit>>,
) -> Check<()> {
    let mut generate = match task {
        Task::Info(_) => None,
        _ => Some(Engine::new().ok_or("engine memory")?),
    };
    #[cfg(feature = "qwen4")]
    let capacity = MAX_LINE.max("Q4 DRAFT ASK 1024 1".len() + 7 * pillm_nuc::qwen4::MAX_CTX);
    // A reservation belongs only to the very next line of this connection.
    // A completed checkpoint, in contrast, may survive a normal DETACH.
    #[cfg(feature = "qwen4")]
    let mut reservation = None;
    #[cfg(not(feature = "qwen4"))]
    let capacity = MAX_LINE;
    let mut line = vec![0u8; capacity];
    let mut n = 0;
    let mut buf = [0u8; 512];
    link.send("READY pillm-nuc/1")?;
    let mut deadline = Deadline::new(900)?;
    loop {
        let count = link.read(&mut buf, &deadline)?;
        if count == 0 {
            return Err("connection closed");
        }
        for (i, &b) in buf[..count].iter().enumerate() {
            if b != b'\n' {
                if n < line.len() {
                    line[n] = b;
                }
                n = (n + 1).min(line.len() + 1);
                continue;
            }
            let request = line
                .get(..n)
                .and_then(|s| core::str::from_utf8(s).ok())
                .filter(|s| {
                    n <= MAX_LINE || s.starts_with("Q4 ASK ") || s.starts_with("Q4 DRAFT ASK ")
                });
            #[cfg(feature = "qwen4")]
            if !request.is_some_and(|s| s.starts_with("Q4 ASK ") || s.starts_with("Q4 DRAFT ASK "))
            {
                reservation = None;
            }
            match request {
                None => link.send("ERROR frame")?,
                Some("PING") => link.send("PONG")?,
                #[cfg(feature = "native-restart")]
                Some(cmd) if cmd.starts_with("RESTART ") => {
                    let clean = matches!(task, Task::Ram(_,store) if store.empty());
                    // Only a completed, quiescent four-column session or an
                    // untouched GPU may retain this specific RAM-only model.
                    #[cfg(feature = "native-generate")]
                    let clean = clean
                        || matches!(task,Task::Ram(_,store) if store.four_model() && (lab.count()==0 || lab.generating()));
                    if let Some(slot) = reset.as_deref_mut().filter(|_| clean && i + 1 == count) {
                        if let Some(permit) = crate::restart_efi::request(cmd, lab, link)? {
                            *slot = Some(permit);
                            return Ok(());
                        }
                    } else {
                        link.send("ERROR restart-not-ready")?;
                    }
                }
                #[cfg(feature = "native-session")]
                Some("IGPU SESSION") if matches!(task, Task::Ram(..)) => {
                    link.send(&alloc::format!(
                        "SESSION id={} max={} ready={}",
                        lab.count(),
                        pillm_nuc::igpu::Lab::MAX,
                        u8::from(pillm_nuc::igpu::can_resume())
                    ))?;
                }
                #[cfg(feature = "qwen4")]
                Some(cmd) if cmd.starts_with("Q4 ") => {
                    // No binary frame may share a read with this line. A
                    // sender must wait for the exact SEND response.
                    if (cmd.starts_with("Q4 PUT ") || cmd.starts_with("Q4 DRAFT "))
                        && i + 1 != count
                    {
                        return Err("early Q4 upload");
                    }
                    match &mut *task {
                        Task::Ram(_, store) if store.empty() && lab.count() == 0 => {
                            store.q4.command(link, &cmd[3..], &mut reservation)?;
                        }
                        _ => link.send("ERROR Q4 mode")?,
                    }
                }
                #[cfg(feature = "qwen4")]
                Some(cmd)
                    if matches!(&*task, Task::Ram(_, s) if s.q4.active())
                        && !matches!(
                            cmd,
                            "CAPS" | "VSTATE" | "CLOCK" | "INFO" | "DETACH" | "QUIT"
                        ) =>
                {
                    // Never mix normal weights, GPU work, or another model
                    // with a verified or partially uploaded Q4 store.
                    if cmd.starts_with("LOAD ") && i + 1 != count {
                        return Err("early upload");
                    }
                    link.send("ERROR Q4 active")?;
                }
                #[cfg(feature = "native-session")]
                Some("IGPU DETACH") if pillm_nuc::igpu::can_resume() => {
                    link.send("DETACHED")?;
                    return Err("gpu session detached");
                }
                #[cfg(feature = "native-generate")]
                Some(cmd) if lab.generating() => {
                    let (Some(engine), Task::Ram(_, store)) = (generate.as_mut(), &mut *task)
                    else {
                        return Err("four-mode");
                    };
                    if cmd.starts_with("FOUR ") {
                        let packed = if engine.active_port() == pillm_nuc::panel::Port::Zswap {
                            store.four_head(true)
                        } else {
                            None
                        };
                        link.send(&lab.four_command(engine, cmd, packed))?;
                    } else if matches!(
                        cmd,
                        "CAPS"
                            | "STATUS"
                            | "STATS"
                            | "VSTATS"
                            | "PSTATS"
                            | "PORTSTATS"
                            | "CLOCK"
                            | "VSTATE"
                            | "ATTNSTATS"
                            | "GLUSTATS"
                            | "REUSE"
                            | "PORT zswap"
                            | "DRAFT 3 40 dep-80-70-70"
                            | "ATTENTION soft"
                            | "SWIGLU wide"
                            | "DETACH"
                    ) || cmd.starts_with(':')
                    {
                        store.command(link, engine, cmd)?;
                    } else {
                        link.send("ERROR four-resident")?;
                    }
                }
                #[cfg(feature = "native-session")]
                Some(cmd) if pillm_nuc::igpu::can_resume() && cmd.starts_with("IGPU NEXT ") => {
                    let report = pillm_nuc::igpu::report(cmd, None, lab);
                    for row in report.lines() {
                        link.send(row)?;
                    }
                    link.send("DONE igpu")?;
                }
                #[cfg(feature = "native-session")]
                Some(cmd) if cmd == "IGPU DETACH" || cmd.starts_with("IGPU NEXT ") => {
                    link.send("ERROR session-not-ready")?;
                }
                #[cfg(feature = "native-ring")]
                Some(cmd) if pillm_nuc::igpu::finished() && !matches!(cmd, "CAPS" | "QUIT") => {
                    link.send("ERROR power-off")?;
                }
                #[cfg(feature = "native-surface")]
                Some(cmd)
                    if pillm_nuc::igpu::power_off_only()
                        && !matches!(
                            cmd,
                            "CAPS"
                                | "QUIT"
                                | "IGPU STRIP"
                                | "IGPU DOT"
                                | "IGPU SIMD"
                                | "IGPU PROJECT"
                                | "IGPU HEAD"
                        ) =>
                {
                    link.send("ERROR reserved")?;
                }
                #[cfg(feature = "native-igpu")]
                Some(cmd)
                    if matches!(task, Task::Ram(..))
                        && (matches!(cmd, "IGPU PROBE" | "IGPU WAKE")
                            || cfg!(feature = "native-ring")
                                && matches!(cmd, "IGPU MAP" | "IGPU ALU")
                            || cfg!(feature = "native-surface")
                                && matches!(cmd, "IGPU SCAN" | "IGPU STRIP" | "IGPU DOT")
                            || cfg!(feature = "native-eu")
                                && matches!(cmd, "IGPU SIMD" | "IGPU PROJECT")
                            || cfg!(feature = "native-head") && cmd == "IGPU HEAD") =>
                {
                    #[cfg(feature = "native-eu")]
                    let data = if matches!(cmd, "IGPU PROJECT" | "IGPU HEAD") {
                        if i + 1 != count {
                            return Err("early tile");
                        }
                        if pillm_nuc::igpu::tile_ready() {
                            let (name, size, seconds) = match cmd {
                                #[cfg(feature = "native-head")]
                                "IGPU HEAD" => ("head", pillm_nuc::igpu::HEAD_BYTES, 180),
                                _ => ("tile", pillm_nuc::igpu::TILE_BYTES, 30),
                            };
                            let mut raw = alloc::vec::Vec::new();
                            raw.try_reserve_exact(size).map_err(|_| "gpu-data-ram")?;
                            raw.resize(size, 0u8);
                            let limit = Deadline::new(seconds)?;
                            // In the generation image, source the fixed head from
                            // the validated full model. Only the pinned 4x2048
                            // FP32 qualification inputs need to cross the LAN.
                            #[cfg(feature = "native-generate")]
                            let (name, mut pos) = if cmd == "IGPU HEAD" {
                                let Task::Ram(_, store) = &mut *task else {
                                    return Err("four-mode");
                                };
                                let head = store.four_head(false).ok_or("four-model")?;
                                raw[..head.len()].copy_from_slice(head);
                                ("four", head.len())
                            } else {
                                (name, 0)
                            };
                            #[cfg(not(feature = "native-generate"))]
                            let mut pos = 0;
                            link.send(&alloc::format!("SEND {name} {}", raw.len() - pos))?;
                            while pos < raw.len() {
                                let got = link.read(&mut raw[pos..], &limit)?;
                                if got == 0 {
                                    return Err("short tile");
                                }
                                pos += got;
                            }
                            Some(raw)
                        } else {
                            None
                        }
                    } else {
                        None
                    };
                    #[cfg(not(feature = "native-eu"))]
                    let data: Option<alloc::vec::Vec<u8>> = None;
                    let report = pillm_nuc::igpu::report(
                        cmd,
                        data.as_deref(),
                        #[cfg(feature = "native-session")]
                        lab,
                    );
                    for row in report.lines() {
                        link.send(row)?;
                    }
                    link.send("DONE igpu")?;
                }
                Some("QUIT") => {
                    link.send("BYE")?;
                    return Ok(());
                }
                Some("INFO") => match task {
                    Task::Info(info) | Task::Ram(info, _) => {
                        for row in info.lines() {
                            link.send(&alloc::format!("INFO {row}"))?;
                        }
                        link.send("DONE info")?;
                    }
                    Task::Model(_) => link.send("ERROR mode")?,
                },
                // Binary data may start only after the SEND response. Never
                // discard bytes or reinterpret an early payload as commands.
                Some(s)
                    if matches!(task, Task::Ram(..))
                        && s.starts_with("LOAD ")
                        && i + 1 != count =>
                {
                    return Err("early upload")
                }
                Some(s) => match (generate.as_mut(), &mut *task) {
                    (Some(engine), Task::Ram(_, store)) => store.command(link, engine, s)?,
                    (Some(engine), Task::Model(model)) => engine.answer(
                        model,
                        s,
                        Default::default(),
                        verifier
                            .as_mut()
                            .map(|v| v as &mut dyn pillm_nuc::GateVerifier),
                        |msg| link.send(msg),
                    )?,
                    _ => link.send("ERROR mode")?,
                },
            }
            n = 0;
            deadline = Deadline::new(900)?;
        }
    }
}

use crate::Check;
use alloc::vec;
use core::time::Duration;
use pillm_nuc::{Engine, MAX_LINE};
use uefi::proto::console::serial::Serial;
use uefi::{boot, Event, Status};

pub struct Deadline(Option<Event>);

impl Deadline {
    pub fn new(seconds: u64) -> Check<Self> {
        // SAFETY: timer only, no callback. Closed before leaving Boot Services.
        let event = unsafe {
            boot::create_event(boot::EventType::TIMER, boot::Tpl::APPLICATION, None, None)
        }
        .map_err(|_| "timer")?;
        let t = Self(Some(event));
        boot::set_timer(
            t.0.as_ref().unwrap(),
            boot::TimerTrigger::Relative(seconds * 10_000_000),
        )
        .map_err(|_| "timer start")?;
        Ok(t)
    }
    pub fn check(&self) -> Check<()> {
        match boot::check_event(self.0.as_ref().unwrap()) {
            Ok(false) => Ok(()),
            Ok(true) => Err("timeout"),
            Err(_) => Err("timer check"),
        }
    }
}
impl Drop for Deadline {
    fn drop(&mut self) {
        if let Some(e) = self.0.take() {
            let _ = boot::close_event(e);
        }
    }
}

pub trait Link {
    fn read(&mut self, buf: &mut [u8], deadline: &Deadline) -> Check<usize>;
    fn send(&mut self, line: &str) -> Check<()>;
}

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

pub fn serve(
    link: &mut impl Link,
    task: &mut Task<'_>,
    verifier: &mut Option<crate::audit::Live>,
) -> Check<()> {
    let mut generate = match task {
        Task::Info(_) => None,
        _ => Some(Engine::new().ok_or("engine memory")?),
    };
    let mut line = vec![0u8; MAX_LINE];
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
            let request = line.get(..n).and_then(|s| core::str::from_utf8(s).ok());
            match request {
                None => link.send("ERROR frame")?,
                Some("PING") => link.send("PONG")?,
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

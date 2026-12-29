//! Bounded UEFI I/O shared by the inference app and LAN launcher.
use crate::Check;
use uefi::{boot, Event};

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

    /// A token may return after device transmission, with its ACK pending.
    /// All other calls retain their synchronous behaviour.
    #[allow(dead_code)] // The signed launcher only uses ordinary send.
    fn token(&mut self, line: &str, _pipeline: bool, _quick: bool) -> Check<bool> {
        self.send(line)?;
        Ok(false)
    }

    #[allow(dead_code)]
    fn pending_ticks(&self) -> u64 {
        0
    }
}

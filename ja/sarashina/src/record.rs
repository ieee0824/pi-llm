//! Fallback only on an unconfigured USB link and a fully verified SARAQPU.LOG.
//! All disk traffic is outside infer(). No USB or UART command can arm it.
use super::{connected, hal_boost_error, hal_flags, infer, now, service, status, uart, State};
use crate::card::journal::{Journal, Record, SLOTS};
use core::fmt::Write;
extern "C" {
    fn hal_log_state(state: u32);
    fn hal_usb_stage() -> u32;
    fn hal_usb_power_tries() -> u32;
    fn hal_usb_attempts() -> u32;
    fn hal_usb_powered() -> u32;
}

const QUESTIONS: [(&str, &[u8; 6]); 3] = [
    ("日本の首都はどこですか。", b"ABCDEF"),
    ("雪が降る季節といえば何ですか。", b"EDCBAF"),
    ("富士山はどこの国にありますか。", b"CDEABF"),
];

fn measure(s: &mut State, file: &[u8], log: &mut Journal) -> Result<(), &'static str> {
    while log.next < SLOTS {
        let slot = log.next;
        let mut record = Record::new();
        status("busy", slot as u32);
        let _ = writeln!(
            record,
            "SLOT {slot} usb_stage={} powered={} power_tries={} attempts={} start_us={}",
            unsafe { hal_usb_stage() },
            unsafe { hal_usb_powered() },
            unsafe { hal_usb_power_tries() },
            unsafe { hal_usb_attempts() },
            now()
        );
        let mut request = super::Ping { buf: [0; 63], n: 0 };
        let frame: &[u8] = match slot {
            0 => b":R",
            1 => b":T",
            _ => {
                let q = (slot - 2) / 6;
                let (text, order) = QUESTIONS[q];
                let mode = order[(slot - 2) % 6] as char;
                let _ = writeln!(record, "TRIAL {} {mode} \"{text}\"", q + 1);
                write!(request, ":{mode}6 {text}").map_err(|_| "prompt")?;
                &request.buf[..request.n]
            }
        };
        let _ = writeln!(record, "pi-llm / sarashina2.2 290MB");
        let mut result = infer(s, file, frame, &mut record);
        if slot >= 2
            && result.is_ok()
            && (unsafe { hal_boost_error() != 0 || hal_flags() & 15 != 0 })
        {
            result = Err("clock");
        }
        if let Err(e) = result {
            let _ = writeln!(record, "ERROR {e}");
        }
        let _ = writeln!(record, "[done]");
        log.commit(&mut record, result.is_ok())?;
        uart::log(format_args!("SARA REC {slot} saved\n"));
        result?;
    }
    Ok(())
}

pub(super) fn if_armed(s: &mut State, file: &[u8]) {
    let mut log = match Journal::open() {
        Ok(j) => j,
        Err("missing") => return,
        Err(e) => {
            uart::log(format_args!("SARA REC disarmed {e}\n"));
            unsafe {
                hal_log_state(3);
            }
            return;
        }
    };
    if connected() {
        return;
    }
    if log.next == SLOTS {
        uart::log(format_args!("SARA REC complete\n"));
        unsafe {
            hal_log_state(2);
        }
        return;
    }
    // Recheck the numerical gate after any reboot. Never rewrite a past slot.
    unsafe {
        hal_log_state(1);
    }
    uart::log(format_args!("SARA REC start {}\n", log.next));
    let result = (|| {
        if log.next > 0 {
            let mut discard = Record::new();
            infer(s, file, b":R", &mut discard)?;
            if log.next > 1 {
                infer(s, file, b":T", &mut discard)?;
            }
        }
        measure(s, file, &mut log)
    })();
    match result {
        Ok(()) => {
            uart::log(format_args!("SARA REC complete\n"));
            unsafe {
                hal_log_state(2);
            }
        }
        Err(e) => {
            uart::log(format_args!("SARA REC failed {e}\n"));
            unsafe {
                hal_log_state(3);
            }
        }
    }
    service();
}

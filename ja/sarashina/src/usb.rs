//! Polled CDC service. On QEMU the same framed protocol can be driven via
//! PL011 when USB is not configured. No command accepts model weights.
use crate::{card, net::Network, sfm, text, uart, BATCH, CTX, MODEL_CRC, MODEL_LEN};
use core::{
    fmt::{self, Write},
    mem::MaybeUninit,
    ptr::{addr_of_mut, read_volatile},
};

extern "C" {
    fn hal_prepare();
    fn hal_connect();
    fn hal_poll();
    fn hal_configured() -> i32;
    fn hal_tx(data: *const u8, len: u32) -> i32;
    fn hal_boost_begin();
    fn hal_boost_end();
    fn hal_boost_error() -> u32;
    fn hal_first_arm() -> u32;
    fn hal_last_arm() -> u32;
    fn hal_arm() -> u32;
    fn hal_temp() -> u32;
    fn hal_flags() -> u32;
    static mut __model_start: [u8; MODEL_LEN];
    static __runtime_end: u8;
}

struct State {
    net: Network,
    tok: text::Tokenizer,
}
#[link_section = ".sara_work"]
static mut WORK: MaybeUninit<State> = MaybeUninit::uninit();
const LINE: usize = text::INPUT + 7;
#[cfg(feature = "record")]
#[path = "record.rs"]
mod record;
struct Receiver {
    line: [u8; LINE],
    n: usize,
    ready: bool,
    ping: bool,
    epoch: u32,
}
static mut RX: Receiver = Receiver {
    line: [0; LINE],
    n: 0,
    ready: false,
    ping: false,
    epoch: 0,
};
static mut STATUS: (&str, u32) = ("boot", 0);
static mut ACTIVE: Option<u32> = None;
static mut LOAD_US: u64 = 0;
static mut SD_MODE: u32 = 0;

// Only this ARM core runs, with interrupts disabled. C calls these two
// functions synchronously inside hal_poll. Never borrow RX across a poll.
#[no_mangle]
extern "C" fn sara_reset() {
    let rx = unsafe { &mut *addr_of_mut!(RX) };
    rx.epoch = rx.epoch.wrapping_add(1);
    rx.n = 0;
    rx.ready = false;
    rx.ping = false;
}
#[no_mangle]
extern "C" fn sara_rx(b: u8) {
    let rx = unsafe { &mut *addr_of_mut!(RX) };
    if rx.ready {
        return;
    }
    if rx.n == 0 {
        if b == b'!' {
            rx.ping = true;
        }
        if b != b':' {
            return;
        }
    }
    if b == b'\r' || b == b'\n' {
        rx.ready = true;
        return;
    }
    if rx.n < LINE {
        rx.line[rx.n] = b;
    }
    rx.n = (rx.n + 1).min(LINE + 1);
}

fn take(buf: &mut [u8; LINE]) -> Option<usize> {
    let rx = unsafe { &mut *addr_of_mut!(RX) };
    if !rx.ready {
        return None;
    }
    let n = rx.n;
    if n <= LINE {
        buf[..n].copy_from_slice(&rx.line[..n]);
    }
    rx.n = 0;
    rx.ready = false;
    Some(n)
}

fn now() -> u64 {
    unsafe {
        let hi = 0x2000_3008 as *const u32;
        loop {
            let h = read_volatile(hi);
            let l = read_volatile(0x2000_3004 as *const u32);
            if h == read_volatile(hi) {
                return (u64::from(h) << 32) | u64::from(l);
            }
        }
    }
}
fn status(s: &'static str, n: u32) {
    unsafe {
        STATUS = (s, n);
    }
}
fn connected() -> bool {
    unsafe { hal_configured() != 0 }
}

pub fn cancelled() -> bool {
    unsafe { ACTIVE.is_some_and(|e| e != RX.epoch) }
}
pub fn prepare() {
    unsafe { hal_prepare() }
}
pub fn loaded(bytes: usize) {
    status("loading", bytes as u32);
    service();
}

fn packet(data: &[u8]) -> bool {
    if connected() {
        return unsafe { hal_tx(data.as_ptr(), data.len() as u32) != 0 };
    }
    for &b in data {
        uart::send(b);
    }
    true
}

struct Ping {
    buf: [u8; 63],
    n: usize,
}
impl Write for Ping {
    fn write_str(&mut self, s: &str) -> fmt::Result {
        let end = self.n + s.len();
        if end > self.buf.len() {
            return Err(fmt::Error);
        }
        self.buf[self.n..end].copy_from_slice(s.as_bytes());
        self.n = end;
        Ok(())
    }
}

#[inline(never)]
pub fn service() {
    unsafe {
        hal_poll();
    }
    if !connected() {
        for _ in 0..32 {
            if let Some(b) = uart::try_read() {
                sara_rx(b);
            } else {
                break;
            }
        }
    }
    if unsafe { RX.ping } {
        let (s, n) = unsafe { STATUS };
        let mut p = Ping { buf: [0; 63], n: 0 };
        let _ = write!(&mut p, "Pi-LLM ready sara-v1 {s} {n:08x}\r\n");
        if packet(&p.buf[..p.n]) {
            unsafe {
                RX.ping = false;
            }
        }
    }
}

struct Reply {
    buf: [u8; 63],
    n: usize,
}
impl Reply {
    fn flush(&mut self) {
        if self.n == 0 {
            return;
        }
        let t = now();
        while !cancelled() && !packet(&self.buf[..self.n]) {
            service();
            if now() - t > 3_000_000 {
                sara_reset();
                break;
            }
        }
        self.n = 0;
    }
    fn byte(&mut self, b: u8) {
        self.buf[self.n] = b;
        self.n += 1;
        if self.n == self.buf.len() || b == b'\n' {
            self.flush();
        }
    }
}
impl Write for Reply {
    fn write_str(&mut self, s: &str) -> fmt::Result {
        for b in s.bytes() {
            self.byte(b);
        }
        Ok(())
    }
}
macro_rules! say {
    ($out:expr,$($args:tt)*) => {{let _=write!($out,$($args)*);}};
}

trait Output: Write {
    fn emit_byte(&mut self, b: u8);
}
impl Output for Reply {
    fn emit_byte(&mut self, b: u8) {
        self.byte(b);
    }
}
#[cfg(feature = "record")]
impl Output for card::journal::Record {
    fn emit_byte(&mut self, b: u8) {
        self.byte(b);
    }
}

fn infer(
    s: &mut State,
    file: &[u8],
    line: &[u8],
    out: &mut impl Output,
) -> Result<(), &'static str> {
    let start = now();
    #[cfg(feature = "qpu")]
    if line == b":T" || line == b":R" {
        unsafe { hal_boost_begin() }
        let result = if line == b":T" {
            crate::accel::check(&mut s.net.proj, file, out)
        } else {
            crate::accel::audit(&mut s.net.proj, file, out)
        };
        unsafe { hal_boost_end() }
        return result;
    }
    let frame = core::str::from_utf8(line).map_err(|_| "utf8")?;
    let (num, prompt) = frame
        .strip_prefix(':')
        .and_then(|v| v.split_once(' '))
        .ok_or("format")?;
    #[cfg(feature = "qpu")]
    let (num, profile) = {
        let (num, mode, profile) = match num.as_bytes().first() {
            Some(&m @ b'A'..=b'F') => (&num[1..], m, true),
            _ => (num, b'A', false),
        };
        crate::accel::begin(mode)?;
        (num, profile)
    };
    let limit = num.parse::<usize>().map_err(|_| "limit")?;
    let mut ids = [0; CTX];
    let n = s.tok.encode(prompt, &mut ids)?;
    if limit == 0 || limit > CTX - n {
        return Err("context");
    }
    say!(out, "INPUT");
    for id in &ids[..n] {
        say!(out, " {id}");
    }
    say!(out, "\r\n");
    if cancelled() {
        return Err("dropped");
    }
    unsafe {
        hal_boost_begin();
    }
    let mut used = 0;
    let mut first = 0;
    let mut last = 0;
    let mut count = 0;
    let mut end = n;
    let mut eos = false;
    'decode: for i in 0..limit {
        #[cfg(feature = "qpu")]
        crate::accel::clear();
        let pred = loop {
            let to = end.min(used + BATCH);
            let result = s.net.advance(file, used, &ids[used..to], to == end, |l| {
                say!(out, "LAYER {to} {l}\r\n");
            });
            #[cfg(feature = "qpu")]
            if crate::accel::failed() {
                unsafe { hal_boost_end() }
                crate::accel::diagnostic(out);
                return Err("qpu");
            }
            if cancelled() {
                break 'decode;
            }
            used = to;
            if let Some(pred) = result {
                break pred;
            }
        };
        let elapsed = now() - start;
        #[cfg(feature = "qpu")]
        if profile {
            crate::accel::report(out, i + 1);
        }
        if count == 0 {
            first = elapsed;
        }
        last = elapsed;
        count += 1;
        status("busy", count);
        say!(
            out,
            "TOKEN {} {} {:08x} {} {:08x} {elapsed}\r\n",
            i + 1,
            pred.best,
            pred.score.to_bits(),
            pred.second,
            pred.runner.to_bits()
        );
        if pred.best == 2 {
            eos = true;
            break;
        }
        ids[end] = pred.best;
        end += 1;
    }
    unsafe {
        hal_boost_end();
    }
    if cancelled() {
        return Err("dropped");
    }
    say!(out, "TEXT ");
    text::emit(&ids[n..end], |b| {
        if b < 32 || b == 127 || b == b'\\' {
            say!(out, "\\x{b:02x}");
        } else {
            out.emit_byte(b);
        }
    });
    say!(out, "\r\n");
    let (err, arm1, arm2, idle, temp, flags, mode, load) = unsafe {
        (
            hal_boost_error(),
            hal_first_arm(),
            hal_last_arm(),
            hal_arm(),
            hal_temp(),
            hal_flags(),
            SD_MODE,
            LOAD_US,
        )
    };
    say!(out,"STATS tokens={count} eos={} first_us={first} decode_us={} total_us={last} run_arm={arm1} end_arm={arm2} idle_arm={idle} boost_error={err} temp_mc={temp} flags={flags} sd_mode={mode} load_us={load}\r\n",eos as u8,last-first);
    Ok(())
}

pub fn halt(reason: &'static str) -> ! {
    unsafe {
        hal_boost_end();
        ACTIVE = None;
    }
    status(reason, card::error());
    loop {
        service();
    }
}

fn load(file: &mut [u8]) -> Result<(), &'static str> {
    let mut why = "init";
    // On an older card a single-block fallback is preferable to asking the
    // Mac to supply weights. Re-initialize before each attempt.
    for (mode, wide, burst) in [(1, true, true), (2, false, true), (3, false, false)] {
        status("loading", 0);
        uart::log(format_args!("SARA SD {mode}\n"));
        let result = card::load(file, wide, burst).and_then(|()| {
            status("checking", MODEL_LEN as u32);
            sfm::validate(file)
        });
        match result {
            Ok(()) => {
                unsafe {
                    SD_MODE = mode;
                }
                return Ok(());
            }
            Err(e) => {
                why = e;
                uart::log(format_args!("SARA SD FAIL {e} {:08x}\n", card::error()));
                if matches!(
                    e,
                    "missing" | "length" | "mbr" | "bpb" | "size" | "fat" | "cluster" | "tail"
                ) {
                    break;
                }
            }
        }
    }
    Err(why)
}

pub fn run() -> ! {
    unsafe {
        hal_connect();
    }
    // Give EP0 an uninterrupted enumeration window before RAM clearing
    // and the relatively long SD initialization. No delay if configured.
    #[cfg(feature = "record")]
    {
        let t = now();
        while !connected() && now() - t < 7_000_000 {
            service();
        }
    }
    let base = addr_of_mut!(__model_start) as usize;
    let end = core::ptr::addr_of!(__runtime_end) as usize;
    assert!(base >= end + 0x100000 && base + MODEL_LEN <= 384 << 20);
    // Initialize the large arrays in place only after the USB controller
    // has been attached. Service EP0 even during workspace initialization.
    let s = unsafe {
        let p = addr_of_mut!(WORK).cast::<State>();
        let n = core::mem::size_of::<State>();
        for i in (0..n).step_by(65536) {
            p.cast::<u8>().add(i).write_bytes(0, (n - i).min(65536));
            service();
        }
        &mut *p
    };
    let file = unsafe { &mut *addr_of_mut!(__model_start) };
    let started = now();
    if let Err(e) = load(file) {
        let msg = match e {
            "model header" | "frame header" | "model crc32" => "corrupt",
            _ => e,
        };
        uart::log(format_args!("SARA ERROR {msg}\n"));
        halt(msg);
    }
    let elapsed = now() - started;
    unsafe {
        LOAD_US = elapsed;
    }
    uart::log(format_args!(
        "SARA MODEL ready crc={MODEL_CRC:08x} load_us={elapsed}\n"
    ));
    #[cfg(feature = "record")]
    if !connected() {
        record::if_armed(s, file);
    }
    let mut buf = [0; LINE];
    loop {
        status("ready", MODEL_CRC);
        service();
        let Some(n) = take(&mut buf) else {
            continue;
        };
        unsafe {
            ACTIVE = Some(RX.epoch);
        }
        status("busy", 0);
        let mut out = Reply { buf: [0; 63], n: 0 };
        say!(&mut out, "pi-llm / sarashina2.2 290MB\r\n");
        let result = if n > LINE {
            Err("length")
        } else {
            infer(s, file, &buf[..n], &mut out)
        };
        if let Err(e) = result {
            say!(&mut out, "ERROR {e}\r\n");
        }
        say!(&mut out, "[done]\r\n");
        unsafe {
            ACTIVE = None;
        }
    }
}

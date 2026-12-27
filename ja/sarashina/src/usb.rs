//! Polled CDC service. On QEMU the same framed protocol can be driven via
//! PL011 when USB is not configured. Only the opt-in dev image accepts
//! an application and model over the link. It never writes the card.
use crate::{card, net::Network, sfm, text, uart, BATCH, CTX, MODEL_CRC, MODEL_LEN};
use core::{
    fmt::{self, Write},
    mem::MaybeUninit,
    ptr::{addr_of_mut, read_volatile},
};
#[cfg(all(feature = "dev", feature = "record"))]
compile_error!("dev firmware cannot write records");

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
    #[cfg(not(feature = "dev"))]
    static mut __model_start: [u8; MODEL_LEN];
    #[cfg(feature = "dev")]
    static mut __model_start: [u8; dev::MODEL_CAP];
    static __runtime_end: u8;
}

struct State {
    net: Network,
    tok: text::Tokenizer,
    #[cfg(any(feature = "prefix-cache", feature = "qwen"))]
    prefix: crate::prefix::Prefix,
}
#[link_section = ".sara_work"]
static mut WORK: MaybeUninit<State> = MaybeUninit::uninit();
const LINE: usize = text::INPUT
    + 9 * cfg!(feature = "qwen") as usize
    + 7
    + cfg!(feature = "pitch") as usize
    + 17 * cfg!(any(feature = "prefix-cache", feature = "qwen")) as usize;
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
    #[cfg(feature = "dev")]
    dev::abort_rx();
    let rx = unsafe { &mut *addr_of_mut!(RX) };
    rx.epoch = rx.epoch.wrapping_add(1);
    rx.n = 0;
    rx.ready = false;
    rx.ping = false;
}
#[no_mangle]
extern "C" fn sara_rx(b: u8) {
    #[cfg(feature = "dev")]
    if dev::raw(b) {
        return;
    }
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
        #[cfg(feature = "kv-k8v7")]
        let _ = write!(&mut p, "Pi-LLM ready sara-dev9 {s} {n:08x}\r\n");
        #[cfg(all(feature = "prefix-cache", not(feature = "kv-k8v7")))]
        let _ = write!(&mut p, "Pi-LLM ready sara-dev8 {s} {n:08x}\r\n");
        #[cfg(all(feature = "scale-lut", not(feature = "prefix-cache")))]
        let _ = write!(&mut p, "Pi-LLM ready sara-dev7 {s} {n:08x}\r\n");
        #[cfg(all(feature = "qwen", not(feature = "qwen-penalty")))]
        let _ = write!(&mut p, "Pi-LLM ready qwen-dev2 {s} {n:08x}\r\n");
        #[cfg(feature = "qwen-penalty")]
        let _ = write!(&mut p, "Pi-LLM ready qwen-dev3 {s} {n:08x}\r\n");
        #[cfg(all(feature = "pitch", not(any(feature = "scale-lut", feature = "qwen"))))]
        let _ = write!(&mut p, "Pi-LLM ready sara-dev6 {s} {n:08x}\r\n");
        #[cfg(all(feature = "dev-fast", not(feature = "pitch")))]
        let _ = write!(&mut p, "Pi-LLM ready sara-dev2 {s} {n:08x}\r\n");
        #[cfg(all(feature = "dev", not(feature = "dev-fast")))]
        let _ = write!(&mut p, "Pi-LLM ready sara-dev1 {s} {n:08x}\r\n");
        #[cfg(not(feature = "dev"))]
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

#[cfg(feature = "dev")]
#[path = "dev.rs"]
mod dev;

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

fn is_eos(id: usize) -> bool {
    if cfg!(feature = "qwen") {
        matches!(id, 151643 | 151645)
    } else {
        id == 2
    }
}

fn infer(
    s: &mut State,
    file: &[u8],
    line: &[u8],
    out: &mut impl Output,
) -> Result<(), &'static str> {
    let start = now();
    #[cfg(any(feature = "prefix-cache", feature = "qwen"))]
    let old = s.prefix.begin();
    #[cfg(feature = "kv-fast-bench")]
    if let Some(which) = line.strip_prefix(b":kvfast ") {
        unsafe { hal_boost_begin() }
        let result = crate::net::kv_eval::fast_bench::run(&mut s.net, which, out);
        unsafe { hal_boost_end() }
        return result;
    }
    #[cfg(feature = "kv-format-probe")]
    if line == b":kvformat" {
        unsafe { hal_boost_begin() }
        let result = crate::net::kv_eval::format::run(&mut s.net, out);
        unsafe { hal_boost_end() }
        return result;
    }
    #[cfg(feature = "kv-probe")]
    if line == b":kvprobe" {
        unsafe { hal_boost_begin() }
        let result = crate::net::kv_eval::probe::run(&mut s.net, out);
        unsafe { hal_boost_end() }
        return result;
    }
    #[cfg(feature = "rans-probe")]
    if let Some(param) = line.strip_prefix(b":rans ") {
        unsafe { hal_boost_begin() }
        let result = crate::accel::rans_probe::run(&mut s.net.proj, file, param, out);
        unsafe { hal_boost_end() }
        let (arm, end, idle, temp, flags, err) = unsafe {
            (
                hal_first_arm(),
                hal_last_arm(),
                hal_arm(),
                hal_temp(),
                hal_flags(),
                hal_boost_error(),
            )
        };
        say!(out,"CLOCK run_arm={arm} end_arm={end} idle_arm={idle} temp_mc={temp} flags={flags} boost_error={err}\r\n");
        return result;
    }
    #[cfg(feature = "stride-probe")]
    if let Some(param) = line.strip_prefix(b":stride ") {
        let pad = core::str::from_utf8(param)
            .ok()
            .and_then(|s| s.parse::<usize>().ok())
            .ok_or("pad")?;
        unsafe { hal_boost_begin() }
        let result = crate::accel::stride::run(&mut s.net.proj, file, pad, out);
        unsafe { hal_boost_end() }
        return result;
    }
    #[cfg(feature = "qwen")]
    if line == b":T" {
        unsafe { hal_boost_begin() }
        let result = crate::accel::check(
            file,
            out,
            #[cfg(feature = "qwen-rescue")]
            &mut s.net.index,
        );
        unsafe { hal_boost_end() }
        return result;
    }
    #[cfg(all(feature = "qpu", not(feature = "qwen")))]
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
    // Request streaming explicitly. Existing clients continue to receive
    // the original TOKEN / TEXT framing and unchanged benchmark output.
    #[cfg(feature = "pitch")]
    let (stream, num) = match num.strip_prefix('~') {
        Some(num) => (true, num),
        None => (false, num),
    };
    #[cfg(any(feature = "prefix-cache", feature = "qwen"))]
    let (session, num) = crate::prefix::parse(num)?;
    #[cfg(any(feature = "prefix-cache", feature = "qwen"))]
    if session != 0 && !stream {
        return Err("session");
    }
    #[cfg(feature = "qwen")]
    let (num, _mode) = {
        let (mode, num) = match num.as_bytes().first() {
            Some(&c @ (b'F' | b'Y')) => (c, &num[1..]),
            _ => (b'F', num),
        };
        crate::accel::begin(mode)?;
        (num, mode)
    };
    #[cfg(all(feature = "qpu", not(feature = "qwen")))]
    let (num, profile, _mode) = {
        let (num, mode, profile) = match num.as_bytes().first() {
            #[cfg(feature = "direct")]
            Some(&crate::accel::DIRECT_MODE) => (&num[1..], crate::accel::DIRECT_MODE, true),
            #[cfg(feature = "prepack")]
            Some(&b'I') => (&num[1..], b'I', true),
            #[cfg(feature = "eager")]
            Some(&b'H') => (&num[1..], b'H', true),
            #[cfg(feature = "pitch")]
            Some(&b'G') => (&num[1..], b'G', true),
            Some(&m @ b'A'..=b'F') => (&num[1..], m, true),
            _ => (num, b'A', false),
        };
        #[cfg(feature = "prepack")]
        if (matches!(mode, b'I' | crate::accel::DIRECT_MODE) && file.len() == MODEL_LEN)
            || (file.len() != MODEL_LEN && matches!(mode, b'B' | b'C' | b'E' | b'G' | b'H'))
        {
            return Err("wrong-layout");
        }
        crate::accel::begin(mode)?;
        (num, profile, mode)
    };
    #[cfg(feature = "qwen")]
    let (mut sampler, num) = crate::net::sample::parse(num)?;
    #[cfg(feature = "qwen-penalty")]
    let (rule, num) = if sampler.is_none() {
        crate::net::penalty::Rule::parse(num)?
    } else {
        (crate::net::penalty::Rule::OFF, num)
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
    #[cfg(not(any(feature = "prefix-cache", feature = "qwen")))]
    let mut used = 0;
    #[cfg(any(feature = "prefix-cache", feature = "qwen"))]
    let mut used = s.prefix.common(old, session, _mode, &ids[..n]);
    #[cfg(any(feature = "prefix-cache", feature = "qwen"))]
    if session != 0 {
        say!(out, "PREFIX {used}\r\n");
    }
    if cancelled() {
        return Err("dropped");
    }
    unsafe {
        hal_boost_begin();
    }
    let mut first = 0;
    let mut last = 0;
    #[cfg(feature = "qwen-bus")]
    crate::accel::bus::reset(false);
    let mut count = 0;
    let mut end = n;
    let mut eos = false;
    #[cfg(feature = "qwen-clock")]
    let mut prefill = [0u64; 8];
    #[cfg(feature = "qwen-counters")]
    let mut cpu = crate::accel::pmu::Profile::default();
    #[cfg(feature = "qwen-twin")]
    let mut twin = crate::net::twin::Twin::default();
    #[cfg(feature = "qwen-pricing")]
    let mut prices = [0u64; 3]; // singleton, rejected pair, committed pair
    #[cfg(feature = "qwen-pricing")]
    let mut queued = None;
    #[cfg(feature = "qwen-timing")]
    let mut ranges = crate::accel::phases::Ranges::default();
    #[cfg(feature = "qwen-budget")]
    let mut budget = crate::accel::phases::Budget::default();
    #[cfg(feature = "qwen-hot")]
    s.net.index.clear();
    'decode: for i in 0..limit {
        #[cfg(feature = "qwen-penalty")]
        s.net.index.penalty[0].prepare(rule, &ids[n..end], None);
        #[cfg(feature = "qwen-pricing")]
        let before = (twin.tries, twin.hits);
        #[cfg(feature = "qwen-clock")]
        if i < 2 {
            s.net.clock.sums.fill(0);
        }
        #[cfg(all(feature = "qpu", not(feature = "qwen")))]
        crate::accel::clear();
        #[cfg(all(target_os = "none", feature = "qwen-rank"))]
        {
            s.net.reduce_head = i > 0 && sampler.is_none() && _mode == b'Y';
            #[cfg(feature = "qwen-packed8")]
            crate::accel::packed::enable(s.net.reduce_head);
            #[cfg(feature = "qwen-factors")]
            crate::accel::factors::enable(s.net.reduce_head);
        }
        #[cfg(feature = "qwen-hot")]
        if i > 0 && sampler.is_none() && _mode == b'Y' {
            s.net.index.add(
                file,
                if i == 1 {
                    &ids[..end]
                } else {
                    &ids[end - 1..end]
                },
            );
        }
        let pred = loop {
            let to = end.min(used + BATCH);
            #[cfg(feature = "qwen-counters")]
            let pmu = crate::accel::pmu::Sample::begin(i, _mode);
            let progress = |l| {
                say!(out, "LAYER {to} {l}\r\n");
            };
            #[cfg(feature = "qwen-twin")]
            let result = if i > 0 && sampler.is_none() && _mode == b'Y' {
                assert!(used + 1 == to && to == end);
                #[cfg(feature = "qwen-depth3")]
                let prediction = twin.next(
                    &mut s.net,
                    file,
                    &ids[..end],
                    i + 1 < limit,
                    limit - i,
                    progress,
                );
                #[cfg(not(feature = "qwen-depth3"))]
                let prediction = twin.next(
                    &mut s.net,
                    file,
                    &ids[..end],
                    i + 1 < limit,
                    #[cfg(feature = "qwen-penalty")]
                    (rule, &ids[n..end]),
                    progress,
                );
                prediction
            } else {
                s.net
                    .advance(file, used, &ids[used..to], to == end, progress)
            };
            #[cfg(not(feature = "qwen-twin"))]
            let result = s
                .net
                .advance(file, used, &ids[used..to], to == end, progress);
            #[cfg(feature = "qwen-counters")]
            if let Some(sample) = pmu {
                sample.finish(&mut cpu);
            }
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
        #[cfg(feature = "qwen")]
        let pred = match &mut sampler {
            Some(sampler) => s.net.sample(sampler, &ids[..end]),
            None => pred,
        };
        #[cfg(feature = "qwen-route")]
        twin.remember_runner(pred.second);
        let elapsed = now() - start;
        #[cfg(all(feature = "qpu", not(feature = "qwen")))]
        if profile {
            crate::accel::report(out, i + 1);
        }
        if count == 0 {
            #[cfg(feature = "qwen-online")]
            unsafe {
                crate::net::online::JOBS = 0;
                crate::net::online::MICROS = 0;
            }
            #[cfg(feature = "qwen-clock")]
            {
                #[cfg(feature = "qwen-counters")]
                unsafe {
                    crate::accel::COUNTS = [0; 26];
                    #[cfg(feature = "qwen-shapes")]
                    {
                        crate::accel::SHAPES = [[0; 8]; 10];
                        #[cfg(feature = "qwen-widths")]
                        {
                            crate::accel::WIDTHS = [[[0; 10]; 12]; 2];
                            #[cfg(feature = "qwen-bus")]
                            crate::accel::bus::reset(true);
                            #[cfg(feature = "qwen-split")]
                            {
                                crate::accel::SPLIT_TIMES = [[0; 3]; 2];
                            }
                        }
                    }
                }
                prefill = s.net.clock.sums;
                s.net.clock.sums.fill(0);
            }
            first = elapsed;
            #[cfg(feature = "qwen-phases")]
            crate::accel::phases::reset();
        }
        #[cfg(feature = "qwen-pricing")]
        if count > 0 {
            let dt = (elapsed - last) as u64;
            #[cfg(feature = "qwen-budget")]
            budget.record(
                s.net.clock.sums,
                twin.tries > before.0,
                twin.hits > before.1,
            );
            // A second result can be returned only by a previous hit.
            // A rejected proposal was followed by another normal step.
            if let Some(us) = queued.take() {
                if twin.hits > before.1 {
                    prices[2] += us + dt;
                    #[cfg(feature = "qwen-timing")]
                    ranges.record(i - 1, 2, us + dt);
                } else {
                    prices[1] += us;
                    #[cfg(feature = "qwen-timing")]
                    ranges.record(i - 1, 1, us);
                }
            }
            if twin.tries > before.0 {
                queued = Some(dt);
            } else if twin.hits == before.1 {
                prices[0] += dt;
                #[cfg(feature = "qwen-timing")]
                ranges.record(i, 0, dt);
            }
        }
        #[cfg(feature = "qwen-depth3")]
        twin.third.account(elapsed - last);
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
        #[cfg(feature = "pitch")]
        if stream {
            // A byte fallback token can split a UTF-8 character. Encode
            // as hex and let the client join successive pieces first.
            say!(out, "PIECE {count} {} ", pred.best);
            if is_eos(pred.best) {
                out.emit_byte(b'-');
            } else {
                const HEX: &[u8; 16] = b"0123456789abcdef";
                text::emit(&[pred.best], |b| {
                    out.emit_byte(HEX[(b >> 4) as usize]);
                    out.emit_byte(HEX[(b & 15) as usize]);
                });
            }
            say!(out, "\r\n");
        }
        if is_eos(pred.best) {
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
    say!(out,"STATS tokens={count} eos={} first_us={first} decode_us={} total_us={last} run_arm={arm1} end_arm={arm2} idle_arm={idle} boost_error={err} temp_mc={temp} flags={flags} sd_mode={mode} load_us={load}",eos as u8,last-first);
    #[cfg(feature = "qwen-online")]
    {
        let (jobs, us, err) = unsafe {
            (
                crate::net::online::JOBS,
                crate::net::online::MICROS,
                crate::net::online::ERROR,
            )
        };
        say!(
            out,
            " attention_jobs={jobs} attention_us={us} attention_error_ppm={err}"
        );
    }
    #[cfg(feature = "qwen-twin")]
    say!(out, " proposed={} verified={}", twin.tries, twin.hits);
    #[cfg(feature = "qwen-clean-only")]
    {
        extern "C" {
            fn hal_q_publish_modes() -> u32;
        }
        say!(out, " publish_modes={}", unsafe { hal_q_publish_modes() });
    }
    #[cfg(feature = "qwen-penalty")]
    say!(
        out,
        " repeat_x100={} repeat_n={}",
        rule.hundredths,
        rule.order
    );
    #[cfg(feature = "qwen-pricing")]
    {
        prices[1] += queued.unwrap_or(0);
        #[cfg(feature = "qwen-budget")]
        for (kind, row) in budget.finish().into_iter().enumerate() {
            for (j, t) in row.into_iter().enumerate() {
                say!(out, " w{kind}{j}={t}");
            }
        }
        #[cfg(feature = "qwen-timing")]
        {
            // An outstanding proposal at EOS or the token cap cannot yield a second token.
            ranges.finish(count as usize, queued);
            for (i, kinds) in ranges.0.into_iter().enumerate() {
                for (k, [n, us]) in kinds.into_iter().enumerate() {
                    say!(out, " r{i}{k}n={n} r{i}{k}t={us}");
                }
            }
            #[cfg(feature = "qwen-phases")]
            for (i, panels) in crate::accel::phases::panels().into_iter().enumerate() {
                for (k, v) in panels.into_iter().enumerate() {
                    for (j, t) in v.into_iter().enumerate() {
                        say!(out, " f{i}{k}{j}={t}");
                    }
                }
            }
        }
        say!(
            out,
            " one_us={} miss_us={} pair_us={}",
            prices[0],
            prices[1],
            prices[2]
        );
    }
    #[cfg(feature = "qwen-packed8")]
    {
        extern "C" {
            fn hal_q_mix_time() -> u32;
            fn hal_q_mix_calls() -> u32;
        }
        say!(
            out,
            " act8_n={} act8_us={}",
            unsafe { hal_q_mix_calls() },
            unsafe { hal_q_mix_time() }
        );
    }
    #[cfg(feature = "qwen-imul")]
    {
        extern "C" {
            fn hal_q_observed(i: u32) -> u32;
        }
        for i in 0..4 {
            say!(out, " imul{i}={}", unsafe { hal_q_observed(i) });
        }
    }
    #[cfg(feature = "qwen-depth3")]
    for i in 0..3 {
        say!(
            out,
            " depth3_n{}={} depth3_us{}={}",
            i + 1,
            twin.third.calls[i],
            i + 1,
            twin.third.us[i]
        );
    }
    #[cfg(feature = "qwen-hot")]
    say!(
        out,
        " shortlist={} offered={}",
        s.net.index.served,
        s.net.index.tried
    );
    #[cfg(feature = "qwen-rescue")]
    {
        #[cfg(feature = "qwen-recheck")]
        say!(out, " full_rescan={}", s.net.index.rechecked);
        let (build, [n, project, probe, gather, tail], [diff, err]) = s.net.index.search_stats();
        say!(out, " search_build_us={build} search_n={n} search_proj_us={project} search_rank_us={probe} search_gather_us={gather} search_tail_us={tail} search_diff={diff} search_error_bits={err}");
    }
    #[cfg(feature = "qwen-clock")]
    {
        extern "C" {
            fn hal_q_v3d() -> u32;
        }
        say!(out, " v3d={}", unsafe { hal_q_v3d() });
        #[cfg(feature = "qwen-row-spill")]
        {
            extern "C" {
                fn hal_q_spill_vpm() -> u32;
            }
            say!(out, " vpm_user_256b={}", unsafe { hal_q_spill_vpm() });
        }
        #[cfg(feature = "qwen-counters")]
        for (k, v) in [
            "jobs",
            "gpu_us",
            "cycles",
            "stall",
            "quads",
            "miss",
            "l2hit",
            "l2miss",
            "submit",
            "during",
            "wait",
            "invalidate",
            "collect",
            "query",
            "dot",
            "softmax",
            "value",
            "q_idle",
            "scoreboard",
            "ic_hit",
            "ic_miss",
            "uc_hit",
            "uc_miss",
            "vdw_stall",
            "vcd_stall",
            "polls",
        ]
        .into_iter()
        .zip(unsafe { crate::accel::COUNTS })
        {
            say!(out, " {k}={v}");
        }
        #[cfg(feature = "qwen-counters")]
        if _mode == b'Y' {
            let (z, parts) = crate::accel::pmu::flow();
            say!(out, " arm_z={z} arm_flow={parts}");
        }
        #[cfg(feature = "qwen-counters")]
        for (k, v) in crate::accel::pmu::NAMES.into_iter().zip(cpu.0) {
            say!(out, " {k}={v}");
        }
        #[cfg(feature = "qwen-scan")]
        for (m, times) in unsafe { crate::accel::scan::PROBE }.into_iter().enumerate() {
            for (j, row) in times.into_iter().enumerate() {
                for (i, n) in row.into_iter().enumerate() {
                    say!(out, " w{m}_{j}_{i}={n}");
                }
            }
        }
        #[cfg(all(feature = "qwen-widths", feature = "qwen-split"))]
        for (w, times) in unsafe { crate::accel::SPLIT_TIMES }.into_iter().enumerate() {
            for (key, us) in ["submit_wait", "get", "sum"].into_iter().zip(times) {
                say!(out, " split{w}_{key}={us}");
            }
        }
        #[cfg(feature = "qwen-bus")]
        for (index, counters) in crate::accel::bus::take().into_iter().enumerate() {
            for (field, value) in counters.into_iter().enumerate() {
                say!(out, " b{index}_{field}={value}");
            }
        }
        #[cfg(feature = "qwen-widths")]
        for (w, rows) in unsafe { crate::accel::WIDTHS }.into_iter().enumerate() {
            for (kind, v) in rows.into_iter().enumerate() {
                if v[0] == 0 {
                    continue;
                }
                for (field, n) in v.into_iter().enumerate() {
                    say!(out, " w{w}_{kind}_{field}={n}");
                }
            }
        }
        #[cfg(feature = "qwen-shapes")]
        for (key, values) in [
            "q1", "q2", "out", "gate", "up", "down", "head", "dend", "gend", "uend",
        ]
        .into_iter()
        .zip(unsafe { crate::accel::SHAPES })
        {
            for (part, n) in ["n", "min", "max", "exec", "tm", "idle", "uc", "l2"]
                .into_iter()
                .zip(values)
            {
                say!(out, " j{key}_{part}={n}");
            }
        }
        for (label, row) in [("p", &prefill), ("d", &s.net.clock.sums)] {
            for (name, &us) in ["misc", "qkv", "attn", "out", "ff", "down", "head", "top"]
                .iter()
                .zip(row)
            {
                say!(out, " {label}_{name}={us}");
            }
        }
    }
    say!(out, "\r\n");
    #[cfg(any(feature = "prefix-cache", feature = "qwen"))]
    if !cancelled() {
        s.prefix.commit(session, _mode, &ids[..n]);
    }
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
    #[cfg(any(feature = "record", feature = "dev"))]
    {
        let t = now();
        while !connected() && now() - t < 7_000_000 && !is_warm() {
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
    #[cfg(feature = "dev")]
    let (file, mut update) = (file, dev::Update::new());
    let started = now();
    let model = &mut file[..MODEL_LEN];
    let result = if is_warm() {
        status("checking", MODEL_LEN as u32);
        #[cfg(feature = "dev")]
        let packed = dev::warm_packed();
        #[cfg(not(feature = "dev"))]
        let packed = false;
        if packed {
            Ok(())
        } else {
            sfm::validate(model)
        }
    } else {
        load(model)
    };
    #[cfg(feature = "qwen-fast")]
    if result.is_ok() {
        status("packing", MODEL_LEN as u32);
        unsafe { hal_boost_begin() }
        s.net.reorder_model(model, false);
        unsafe { hal_boost_end() }
    }
    #[cfg(feature = "prepack")]
    let result = result.and_then(|()| {
        const _: () = assert!(dev::MODEL_CAP == sfm::pack::LOW_CAP);
        status("packing", MODEL_LEN as u32);
        unsafe { hal_boost_begin() }
        let prepared = sfm::pack::prepare(&mut s.net.proj.dec, file, dev::warm_packed());
        unsafe { hal_boost_end() }
        update.packed = prepared?;
        Ok(())
    });
    if let Err(e) = result {
        let msg = match e {
            "model header" | "frame header" | "model crc32" => "corrupt",
            _ => e,
        };
        uart::log(format_args!("SARA ERROR {msg}\n"));
        #[cfg(not(feature = "dev"))]
        halt(msg);
        #[cfg(feature = "dev")]
        {
            update.valid = false;
        }
    }
    let elapsed = now() - started;
    unsafe {
        LOAD_US = elapsed;
    }
    if result.is_ok() {
        uart::log(format_args!(
            "SARA MODEL ready crc={MODEL_CRC:08x} load_us={elapsed}\n"
        ));
    }
    #[cfg(feature = "record")]
    if !connected() {
        record::if_armed(s, file);
    }
    let mut buf = [0; LINE];
    loop {
        status("ready", MODEL_CRC);
        #[cfg(feature = "dev")]
        if !update.valid {
            status("recovery", 0);
        }
        service();
        let Some(n) = take(&mut buf) else {
            continue;
        };
        unsafe {
            ACTIVE = Some(RX.epoch);
        }
        status("busy", 0);
        let mut out = Reply { buf: [0; 63], n: 0 };
        #[cfg(feature = "dev")]
        if n <= LINE && buf[..n].starts_with(b":dev ") {
            #[cfg(any(feature = "prefix-cache", feature = "qwen"))]
            if !matches!(&buf[..n], b":dev info" | b":dev caps") {
                s.prefix.begin();
            }
            if let Err(e) = update.request(
                &buf[..n],
                file,
                &mut out,
                #[cfg(feature = "qwen-fast")]
                &mut s.net,
            ) {
                if !cancelled() {
                    say!(&mut out, "DEV error {e}\r\n");
                }
            }
            unsafe {
                ACTIVE = None;
            }
            continue;
        } else if !update.valid {
            say!(&mut out, "ERROR recovery\r\n[done]\r\n");
            unsafe {
                ACTIVE = None;
            }
            continue;
        }
        #[cfg(feature = "qwen")]
        say!(&mut out, "pi-llm / qwen2.5-coder 0.5B QW41\r\n");
        #[cfg(all(feature = "dev", not(feature = "qwen")))]
        say!(&mut out, "pi-llm / sarashina2.2 SFM2\r\n");
        #[cfg(not(feature = "dev"))]
        say!(&mut out, "pi-llm / sarashina2.2 290MB\r\n");
        let result = if n > LINE {
            #[cfg(any(feature = "prefix-cache", feature = "qwen"))]
            s.prefix.begin();
            Err("length")
        } else {
            #[cfg(feature = "prepack")]
            let len = if update.packed.is_some() {
                dev::MODEL_CAP
            } else {
                MODEL_LEN
            };
            #[cfg(not(feature = "prepack"))]
            let len = MODEL_LEN;
            infer(s, &file[..len], &buf[..n], &mut out)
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

#[inline]
fn is_warm() -> bool {
    #[cfg(feature = "dev")]
    return dev::warm();
    #[cfg(not(feature = "dev"))]
    false
}

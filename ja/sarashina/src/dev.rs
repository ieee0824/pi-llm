//! Volatile updates for a Pi attached to a trusted development host.
//! The dev image has no SD write command. A new model can replace the
//! original only in RAM; inference stays disabled until the pair is valid.
use super::*;
use core::slice;
const IMAGE: usize = 0x1780_0000;
const IMAGE_CAP: usize = (384 << 20) - IMAGE;
pub(super) const MODEL_CAP: usize = IMAGE - 0x0500_0000;
const CHUNK: usize = 32768;
const _: () = assert!(MODEL_LEN <= MODEL_CAP);
#[used]
#[link_section = ".dev_header"]
static MODEL_ID: [u32; 2] = [MODEL_LEN as u32, MODEL_CRC];

extern "C" {
    fn hal_dev_warm() -> i32;
    fn hal_dev_crc() -> u32;
    fn hal_dev_idle() -> i32;
    #[cfg(feature = "pitch")]
    fn hal_arm_bytes() -> u32;
    fn dev_jump(len: u32, crc: u32, packed: u32) -> !;
}
pub(super) fn warm() -> bool {
    unsafe { hal_dev_warm() != 0 }
}

pub(super) fn warm_packed() -> bool {
    cfg!(feature = "prepack") && unsafe { hal_dev_warm() == 2 }
}

// No DMA/IRQs. Only the synchronous poll callbacks mutate the incoming
// chunk. Never hold a reference to it across service() or Reply::flush.
struct Raw {
    count: usize,
    want: usize,
    quoted: bool,
    escape: bool,
    broken: bool,
    bytes: [u8; CHUNK],
}
static mut INCOMING: Raw = Raw {
    count: 0,
    want: 0,
    quoted: false,
    escape: false,
    broken: false,
    bytes: [0; CHUNK],
};
pub(super) fn abort_rx() {
    unsafe {
        INCOMING.want = 0;
        INCOMING.count = 0;
    }
}
pub(super) fn raw(mut b: u8) -> bool {
    let r = unsafe { &mut *addr_of_mut!(INCOMING) };
    if r.want == 0 {
        return false;
    }
    if r.count < r.want && !r.broken {
        if r.quoted {
            // A valid suffix contains neither command starter, even if
            // the receiver timed out in the middle of an escape pair.
            if r.escape {
                r.escape = false;
                b ^= 0x20;
                if !matches!(b, b'!' | b':' | 0x7d) {
                    r.broken = true;
                    return true;
                }
            } else if b == 0x7d {
                r.escape = true;
                return true;
            } else if matches!(b, b'!' | b':') {
                r.broken = true;
                return true;
            }
        }
        r.bytes[r.count] = b;
        r.count += 1;
    }
    true
}

fn number(s: Option<&str>) -> Result<u32, &'static str> {
    let s = s.ok_or("args")?;
    if s.len() != 8 {
        return Err("number");
    }
    u32::from_str_radix(s, 16).map_err(|_| "number")
}
fn wait_idle() -> Result<(), &'static str> {
    let t = now();
    while unsafe { hal_dev_idle() == 0 } {
        service();
        if cancelled() || now() - t > 2_000_000 {
            return Err("idle");
        }
    }
    if cancelled() {
        return Err("link");
    }
    Ok(())
}

pub(super) struct Update {
    pub(super) valid: bool,
    // Physical layout of the active lower bank. The model ID always
    // refers to the canonical archive on SD/the development host.
    pub(super) packed: Option<(u32, u32)>,
    len: usize,
    crc: u32,
    k: usize,
    m: usize,
    model_len: usize,
    model_crc: u32,
    phase: &'static str,
    running: u32,
    #[cfg(feature = "pitch")]
    original: Option<card::Original>,
    #[cfg(feature = "pitch")]
    source_end: usize,
}
impl Update {
    pub(super) fn new() -> Self {
        Self {
            valid: true,
            packed: None,
            len: 0,
            crc: 0,
            k: 0,
            m: 0,
            model_len: 0,
            model_crc: 0,
            phase: "idle",
            running: 0,
            #[cfg(feature = "pitch")]
            original: None,
            #[cfg(feature = "pitch")]
            source_end: 0,
        }
    }
    fn report(&self, out: &mut Reply) {
        let src = if warm() { "ram" } else { "sd" };
        let image = unsafe { hal_dev_crc() };
        let ok = self.valid as u8;
        let (p, len, crc, k, m) = (self.phase, self.len, self.crc, self.k, self.m);
        say!(out,"DEV info {src} {image:08x} {MODEL_LEN:08x} {MODEL_CRC:08x} {ok} {p} {len:08x} {crc:08x} {k:08x} {m:08x}\r\n");
    }
    fn image_ready(&mut self, image: &[u8]) -> Result<(), &'static str> {
        self.phase = "error";
        if self.running != self.crc || sfm::crc32(0, image) != self.crc {
            return Err("image-crc");
        }
        // ARM unconditional branch over magic and the two model words.
        if sfm::u32at(image, 0) != 0xea000003 || &image[4..12] != b"PILLMDEV" {
            return Err("image");
        }
        self.model_len = sfm::u32at(image, 12) as usize;
        self.model_crc = sfm::u32at(image, 16);
        if !(5..=MODEL_CAP).contains(&self.model_len) {
            return Err("model-size");
        }
        let abi = if cfg!(feature = "scale-bits") {
            b"P4V3"
        } else if cfg!(feature = "direct") {
            b"P4V2"
        } else {
            b"P4V1"
        };
        let compatible =
            self.packed.is_none() || (sfm::u32at(image, 20) == 0xea000000 && &image[24..28] == abi);
        if self.valid && compatible && self.model_len == MODEL_LEN && self.model_crc == MODEL_CRC {
            self.phase = "ready";
        } else {
            self.phase = "model";
        }
        self.running = 0;
        Ok(())
    }
    // This is the only RAM destination for executable data. A complete
    // image must be assembled monotonically before image_ready can see it.
    fn append_code(&mut self, chunk: &[u8]) -> Result<(), &'static str> {
        if self.phase != "kernel" || chunk.len() > self.len - self.k {
            return Err("kernel-range");
        }
        unsafe {
            core::ptr::copy_nonoverlapping(
                chunk.as_ptr(),
                (IMAGE + self.k) as *mut u8,
                chunk.len(),
            );
        }
        self.k += chunk.len();
        self.running = sfm::crc32(self.running, chunk);
        if self.k == self.len {
            self.image_ready(unsafe { slice::from_raw_parts(IMAGE as *const u8, self.len) })?;
        }
        Ok(())
    }

    // Only these five immutable tables are eligible. There is no arbitrary
    // source address in the protocol. On a miss the Mac sends literal bytes.
    #[cfg(all(feature = "dev-fast", not(feature = "qwen")))]
    fn reuse(
        &mut self,
        pos: usize,
        id: usize,
        n: usize,
        crc: u32,
        out: &mut Reply,
    ) -> Result<(), &'static str> {
        if self.phase != "kernel" || pos != self.k || n == 0 || n > self.len - self.k {
            return Err("range");
        }
        let table = match id {
            0..=3 => text::TABLES[id],
            4 => crate::net::ROPE,
            #[cfg(feature = "scale-lut")]
            5 | 6 => sfm::extra_table(id).ok_or("table")?,
            _ => return Err("table"),
        };
        if n != table.len() || sfm::crc32(0, table) != crc {
            say!(out, "DEV miss {pos:08x}\r\n");
            return Ok(());
        }
        self.append_code(table)?;
        say!(out, "DEV ok {:08x} {}\r\n", self.k, self.phase);
        Ok(())
    }

    // Reload the original MODEL.SFM only. No filenames, sector numbers or
    // pointers are supplied by the host, and the card remains read-only.
    #[cfg(feature = "dev-fast")]
    fn from_sd(&mut self, file: &mut [u8], out: &mut Reply) -> Result<(), &'static str> {
        if self.phase != "model" || self.model_len != 290_107_570 || self.model_crc != 0x96b9_bf49 {
            return Err("sd-model");
        }
        self.phase = "error";
        self.valid = false;
        self.packed = None;
        self.m = 0;
        status("loading", 0);
        say!(out, "DEV reading\r\n");
        // The host polls ! while a long read is in progress, then asks
        // for the final phase. Never respond asynchronously on that pipe.
        let bytes = &mut file[..self.model_len];
        for (wide, burst) in [(true, true), (false, true), (false, false)] {
            if card::load(bytes, wide, burst).is_ok() && &bytes[..5] == b"SFM2\x64" {
                status("checking", bytes.len() as u32);
                let mut crc = 0;
                for b in bytes.chunks(65536) {
                    service();
                    crc = sfm::crc32(crc, b);
                }
                if crc == self.model_crc {
                    self.m = self.model_len;
                    self.phase = "ready";
                    break;
                }
            }
        }
        Ok(())
    }
    // Weight bytes become valid only as one checked archive. Neither a
    // failed SD range nor a partial USB transfer can reach dev_jump.
    fn finish_part(&mut self, next: usize, file: &[u8]) -> Result<(), &'static str> {
        self.running = sfm::crc32(self.running, &file[self.m..next]);
        self.m = next;
        if next == self.model_len {
            self.phase = "error";
            if &file[..5] != b"SFM2\x64" || self.running != self.model_crc {
                return Err("model-crc");
            }
            self.phase = "ready";
        }
        Ok(())
    }

    #[cfg(feature = "pitch")]
    fn seed(
        &mut self,
        pos: usize,
        src: usize,
        n: usize,
        crc: u32,
        file: &mut [u8],
        out: &mut Reply,
    ) -> Result<(), &'static str> {
        use card::Original;
        if self.phase != "model"
            || pos != self.m
            || !(1..=2 << 20).contains(&n)
            || n > self.model_len - self.m
            || src > Original::SIZE
            || n > Original::SIZE - src
            || src < self.source_end
        {
            return Err("seed-range");
        }
        if self.original.is_none() {
            self.original = Some(Original::open()?);
        }
        let next = pos + n;
        self.valid = false;
        self.packed = None;
        let dest = &mut file[pos..next];
        let r = self.original.as_mut().unwrap().read_at(src, dest);
        if let Err(e) = r {
            self.original = None;
            return Err(e);
        }
        if sfm::crc32(0, dest) != crc {
            // Do not advance either offset. A future explicit resume may
            // retry with a fresh card cursor, or send the literal instead.
            self.original = None;
            return Err("seed-crc");
        }
        self.source_end = src + n;
        self.finish_part(next, file)?;
        say!(out, "DEV ok {next:08x} {}\r\n", self.phase);
        Ok(())
    }
    fn receive(
        &mut self,
        quoted: bool,
        offset: usize,
        n: usize,
        crc: u32,
        file: &mut [u8],
        out: &mut Reply,
    ) -> Result<(), &'static str> {
        let (pos, end) = match self.phase {
            "kernel" => (self.k, self.len),
            "model" => (self.m, self.model_len),
            _ => return Err("phase"),
        };
        if offset != pos || n == 0 || n > CHUNK || n > end - pos {
            return Err("range");
        }
        unsafe {
            INCOMING.count = 0;
            INCOMING.quoted = quoted;
            INCOMING.escape = false;
            INCOMING.broken = false;
            INCOMING.want = n;
        }
        say!(out, "DEV send {offset:08x}\r\n");
        let mut last = now();
        let mut prev = 0;
        loop {
            service();
            if unsafe { INCOMING.broken } {
                abort_rx();
                return Err("encoding");
            }
            let count = unsafe { INCOMING.count };
            // Polling can be delayed by the host. Account for bytes
            // already accepted before checking the inactivity timeout.
            if count != prev {
                last = now();
                prev = count;
            }
            if cancelled() || now() - last > 5_000_000 {
                abort_rx();
                return Err("interrupted");
            }
            if count == n {
                break;
            }
        }
        abort_rx();
        // This block does not poll the transport.
        let b = unsafe { &(*addr_of_mut!(INCOMING)).bytes };
        let chunk = &b[..n];
        if sfm::crc32(0, chunk) != crc {
            return Err("chunk-crc");
        }
        let next = pos + n;
        if self.phase == "kernel" {
            self.append_code(chunk)?;
        } else {
            self.valid = false;
            self.packed = None;
            file[pos..next].copy_from_slice(chunk);
            self.finish_part(next, file)?;
        }
        let phase = self.phase;
        say!(out, "DEV ok {next:08x} {phase}\r\n");
        Ok(())
    }
    pub(super) fn request(
        &mut self,
        line: &[u8],
        file: &mut [u8],
        out: &mut Reply,
        #[cfg(feature = "qwen-fast")] net: &mut Network,
    ) -> Result<(), &'static str> {
        let mut parts = core::str::from_utf8(&line[5..])
            .map_err(|_| "command")?
            .split_ascii_whitespace();
        match parts.next() {
            Some("info") if parts.next().is_none() => self.report(out),
            #[cfg(feature = "qwen")]
            Some("caps") if parts.next().is_none() => {
                let checked = crate::accel::verified() as u8;
                let arm = unsafe { hal_arm_bytes() };
                say!(out, "DEV caps Y {checked} {arm:08x} qw41\r\n");
            }
            #[cfg(all(feature = "pitch", not(feature = "qwen")))]
            Some("caps") if parts.next().is_none() => {
                let mode = if cfg!(feature = "eager") { 'H' } else { 'G' };
                let checked = crate::accel::verified() as u8;
                let arm = unsafe { hal_arm_bytes() };
                #[cfg(feature = "prepack")]
                if let Some((convert, verify)) = self.packed {
                    let (_, low, high, crc) = crate::PACK_INFO;
                    let (mode, layout) = if cfg!(feature = "scale-bits") {
                        (crate::accel::DIRECT_MODE as char, "q4bits")
                    } else if cfg!(feature = "direct") {
                        (crate::accel::DIRECT_MODE as char, "q4x16")
                    } else {
                        ('I', "q4")
                    };
                    say!(out, "DEV caps {mode} {checked} {arm:08x} {layout} {convert} {verify} {low} {high} {crc:08x}\r\n");
                    return Ok(());
                }
                say!(out, "DEV caps {mode} {checked} {arm:08x} sfm2\r\n");
            }
            Some("begin") => {
                let len = number(parts.next())? as usize;
                let crc = number(parts.next())?;
                if parts.next().is_some() || !(32..=IMAGE_CAP).contains(&len) {
                    return Err("length");
                }
                *self = Self {
                    valid: self.valid,
                    packed: self.packed,
                    len,
                    crc,
                    phase: "kernel",
                    ..Self::new()
                };
                self.report(out);
            }
            Some(verb @ ("data" | "quoted")) => {
                if verb == "quoted" && !cfg!(feature = "pitch") {
                    return Err("command");
                }
                let pos = number(parts.next())? as usize;
                let len = number(parts.next())? as usize;
                let crc = number(parts.next())?;
                if parts.next().is_some() {
                    return Err("args");
                }
                self.receive(verb == "quoted", pos, len, crc, file, out)?;
            }
            #[cfg(all(feature = "dev-fast", not(feature = "qwen")))]
            Some("copy") => {
                let pos = number(parts.next())? as usize;
                let id = number(parts.next())? as usize;
                let n = number(parts.next())? as usize;
                let crc = number(parts.next())?;
                if parts.next().is_some() {
                    return Err("args");
                }
                self.reuse(pos, id, n, crc, out)?;
            }
            #[cfg(feature = "pitch")]
            Some("seed") => {
                let pos = number(parts.next())? as usize;
                let src = number(parts.next())? as usize;
                let n = number(parts.next())? as usize;
                let crc = number(parts.next())?;
                if parts.next().is_some() {
                    return Err("args");
                }
                self.seed(pos, src, n, crc, file, out)?;
            }
            #[cfg(feature = "dev-fast")]
            Some("sd") if parts.next().is_none() => self.from_sd(file, out)?,
            Some("run") => {
                let crc = number(parts.next())?;
                if self.phase != "ready" || self.crc != crc || parts.next().is_some() {
                    return Err("not-ready");
                }
                wait_idle()?;
                say!(out, "DEV go {crc:08x}\r\n");
                wait_idle()?;
                #[cfg(feature = "qwen-fast")]
                if self.valid {
                    // A new model clears valid on its first write. Only
                    // the original CRC-checked image needs restoration.
                    status("packing", MODEL_LEN as u32);
                    unsafe { hal_boost_begin() }
                    net.reorder_model(&mut file[..MODEL_LEN], true);
                    unsafe { hal_boost_end() }
                }
                unsafe { dev_jump(self.len as u32, crc, u32::from(self.packed.is_some())) }
            }
            _ => return Err("command"),
        }
        Ok(())
    }
}

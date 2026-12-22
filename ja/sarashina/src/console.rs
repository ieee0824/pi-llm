use crate::{net::Network, sfm, text, uart, BATCH, CTX, FRAMES, MODEL_CRC, MODEL_LEN};

macro_rules! log {
    ($($args:tt)*) => {uart::log(format_args!($($args)*))};
}

struct State {
    net: Network,
    tok: text::Tokenizer,
}

static mut STATE: core::mem::MaybeUninit<State> = core::mem::MaybeUninit::uninit();

fn request<'a>(buf: &'a mut [u8], after_cr: &mut bool) -> Result<&'a str, &'static str> {
    let mut i = 0;
    loop {
        let b = uart::read();
        // A raw terminal can send CR instead of LF. Consume the optional
        // LF of a CRLF pair only when we next read, without blocking on it.
        let skip = *after_cr && b == b'\n';
        *after_cr = b == b'\r';
        if skip {
            continue;
        }
        if *after_cr || b == b'\n' {
            break;
        }
        if i < buf.len() {
            buf[i] = b;
        }
        i = (i + 1).min(buf.len() + 1);
    }
    if i > buf.len() {
        return Err("line length");
    }
    core::str::from_utf8(&buf[..i]).map_err(|_| "utf8")
}

fn command(s: &mut State, file: &[u8], line: &str) -> Result<(), &'static str> {
    if line == "!" {
        for (i, f) in FRAMES.iter().enumerate() {
            assert!(s.net.proj.dec.audit(file, f), "tile {i}");
            if (i + 1) % 50 == 0 {
                log!("AUDIT {}\n", i + 1);
            }
        }
        log!("AUDIT {}\n", FRAMES.len());
        return Ok(());
    }
    let (limit, prompt) = line.split_once(' ').ok_or("format")?;
    let limit = limit.parse::<usize>().map_err(|_| "limit")?;
    let mut ids = [0usize; CTX];
    let n = s.tok.encode(prompt, &mut ids)?;
    if limit > CTX - n {
        return Err("context");
    }
    log!("INPUT");
    for id in &ids[..n] {
        log!(" {id}");
    }
    log!("\n");
    if limit == 0 {
        return Ok(());
    }
    let mut used = 0;
    let mut end = n;
    for i in 0..limit {
        let pred = loop {
            let to = end.min(used + BATCH);
            let p = s.net.advance(file, used, &ids[used..to], to == end, |l| {
                log!("LAYER {to} {l}\n");
            });
            used = to;
            if let Some(p) = p {
                break p;
            }
        };
        log!(
            "TOKEN {} {} {:08x} {} {:08x}\n",
            i + 1,
            pred.best,
            pred.score.to_bits(),
            pred.second,
            pred.runner.to_bits()
        );
        if pred.best == 2 {
            break;
        }
        ids[end] = pred.best;
        end += 1;
    }
    log!("TEXT ");
    text::emit(&ids[n..end], |b| {
        if b < 32 || b == 127 || b == b'\\' {
            log!("\\x{b:02x}");
        } else {
            uart::send(b);
        }
    });
    log!("\n");
    Ok(())
}

pub fn run() -> ! {
    extern "C" {
        static __model_start: [u8; MODEL_LEN];
        static __bss_end: u8;
    }
    // Only one core and no interrupt handlers. Neither the input nor any
    // model dimensions can change the linker-reserved ranges at runtime.
    let file = unsafe { &__model_start };
    let bss = core::ptr::addr_of!(__bss_end) as usize;
    let base = file.as_ptr() as usize;
    log!("SARA ZERO model={MODEL_LEN} base={base:08x} bss_end={bss:08x} ctx={CTX} batch={BATCH}\n");
    assert!(base >= bss + 0x100000 && base + MODEL_LEN <= 384 << 20);
    if let Err(e) = sfm::validate(file) {
        panic!("{e}");
    }
    log!("CRC {MODEL_CRC:08x}\n");
    // Use the .bss storage in place. All state fields are numeric arrays,
    // so the all-zero pattern is valid. Never allocate State on the stack.
    let s = unsafe {
        let p = core::ptr::addr_of_mut!(STATE).cast::<State>();
        p.write_bytes(0, 1);
        &mut *p
    };
    let mut line = [0u8; text::INPUT + 6];
    let mut after_cr = false;
    loop {
        log!("READY\n");
        if let Err(e) = request(&mut line, &mut after_cr).and_then(|q| command(s, file, q)) {
            log!("REJECT {e}\n");
        } else {
            log!("DONE\n");
        }
    }
}

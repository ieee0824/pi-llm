//! Temporary, read-only host mapping to compare the guest arithmetic with
//! llama.cpp. Run chunks.py on these immutable files first. Never map a
//! partial file or edit a file while it is mapped.
use pillm_nuc::qwen4::{end_token, Question, Runtime, Source, CHUNK, FILES};
use std::{
    cell::{Cell, RefCell},
    env,
    fs::{File, OpenOptions},
    io::{self, BufWriter, Read, Write},
    os::fd::AsRawFd,
    path::PathBuf,
    ptr::NonNull,
};

struct Map {
    data: NonNull<u8>,
    size: usize,
}

impl Map {
    fn open(f: File, size: usize) -> io::Result<Self> {
        let meta = f.metadata()?;
        if !meta.is_file() || meta.len() != size as u64 {
            return Err(io::Error::other("file size"));
        }
        // SAFETY: read-only private mapping of the just-checked entire file.
        let p = unsafe {
            libc::mmap(
                std::ptr::null_mut(),
                size,
                libc::PROT_READ,
                libc::MAP_PRIVATE,
                f.as_raw_fd(),
                0,
            )
        };
        if p == libc::MAP_FAILED {
            return Err(io::Error::last_os_error());
        }
        let data = NonNull::new(p.cast()).ok_or_else(|| io::Error::other("null mapping"))?;
        Ok(Self { data, size })
    }
    fn bytes(&self) -> &[u8] {
        // SAFETY: the owner keeps the mapping live. The caller guarantees
        // the pinned files stay immutable for the duration of this process.
        unsafe { std::slice::from_raw_parts(self.data.as_ptr(), self.size) }
    }
}

impl Drop for Map {
    fn drop(&mut self) {
        // SAFETY: no remaining borrows, sole owner of this whole mapping.
        unsafe {
            libc::munmap(self.data.as_ptr().cast(), self.size);
        }
    }
}

struct Data {
    files: Vec<Map>,
    trace: RefCell<Option<BufWriter<File>>>,
    pos: Cell<usize>,
    trace_pos: Option<usize>,
    routes_only: bool,
}

impl Source for Data {
    fn span(&self, mut offset: usize) -> Option<&[u8]> {
        // Enforce both host file boundaries and the independent EFI page
        // boundaries. Use the logical offset before subtracting shard sizes.
        let left = CHUNK - offset % CHUNK;
        for map in &self.files {
            if offset < map.size {
                let available = left.min(map.size - offset);
                return map.bytes().get(offset..offset + available);
            }
            offset -= map.size;
        }
        None
    }
    fn trace(&self, l: usize, n: &str, v: &[f32]) {
        if self.routes_only && !matches!(n, "ffn_moe_topk" | "ffn_moe_weights_norm") {
            return;
        }
        if v.len() > 65536 || self.trace_pos.is_some_and(|p| p != self.pos.get()) {
            return;
        }
        if let Some(dst) = self.trace.borrow_mut().as_mut() {
            writeln!(dst, "{} {}-{} {}", self.pos.get(), n, l, v.len()).unwrap();
            for &x in v {
                dst.write_all(&x.to_le_bytes()).unwrap();
            }
        }
    }
}

fn create(p: &str) -> io::Result<BufWriter<File>> {
    Ok(BufWriter::new(
        OpenOptions::new().write(true).create_new(true).open(p)?,
    ))
}

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let args: Vec<_> = env::args().collect();
    if !(args.len() == 3 || args.len() == 4) {
        return Err("usage: qwen4-host LIMIT LOGITS [TRACE] < input.ids".into());
    }
    let mut text = String::new();
    io::stdin().take(32769).read_to_string(&mut text)?;
    if text.len() > 32768 {
        return Err("long input".into());
    }
    let q = Question::parse(&format!("{} 1 {}", args[1], text.trim())).ok_or("question")?;
    let dir = PathBuf::from(env::var_os("Q4_CACHE").ok_or("Q4_CACHE")?);
    let mut files = Vec::new();
    for (i, size) in FILES.iter().copied().enumerate() {
        let path = dir.join(format!("Qwen4-35B-A3B-Q4_K_M-{:05}-of-00003.gguf", i + 1));
        files.push(Map::open(File::open(path)?, size)?);
    }
    // Optional host diagnostics. Keep the normal first-row file and full trace
    // unchanged unless the caller explicitly requests more or less data.
    let all_scores = env::var_os("Q4_ALL_SCORES").is_some_and(|s| s == "1");
    let routes_only = env::var_os("Q4_TRACE_ROUTES").is_some_and(|s| s == "1");
    if routes_only && args.len() != 4 {
        return Err("Q4_TRACE_ROUTES requires a trace".into());
    }
    let trace_pos = env::var_os("Q4_TRACE_POS")
        .map(|s| s.to_string_lossy().parse::<usize>())
        .transpose()?;
    if trace_pos.is_some_and(|p| args.len() != 4 || p >= q.tokens.len() + q.limit - 1) {
        return Err("Q4_TRACE_POS requires a trace and an in-range position".into());
    }
    let trace = args.get(3).map(|path| create(path)).transpose()?;
    let data = Data {
        files,
        trace: RefCell::new(trace),
        pos: Cell::new(0),
        trace_pos,
        routes_only,
    };
    let mut scores = create(&args[2])?;
    let mut rt = Runtime::new(false)?;
    rt.reset_for(&q);
    let mut next = 0;
    let start = std::time::Instant::now();
    for pos in 0..q.tokens.len() + q.limit - 1 {
        data.pos.set(pos);
        let id = q.tokens.get(pos).copied().unwrap_or(next);
        if let Some(y) = rt.forward(&data, id, pos + 1 >= q.tokens.len())? {
            if all_scores || pos + 1 == q.tokens.len() {
                for &v in y.logits {
                    scores.write_all(&v.to_le_bytes())?;
                }
                scores.flush()?;
            }
            let [a, b] = y.ids;
            println!(
                "TOKEN {pos} {a} {b} {:08x} {:08x}",
                y.logits[a as usize].to_bits(),
                y.logits[b as usize].to_bits()
            );
            next = a;
            if end_token(next) {
                break;
            }
        }
        eprintln!(
            "processed {} in {:.3}s",
            pos + 1,
            start.elapsed().as_secs_f64()
        );
    }
    if let Some(trace) = data.trace.borrow_mut().as_mut() {
        trace.flush()?;
    }
    Ok(())
}

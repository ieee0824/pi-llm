//! Minimal OpenCL surface for one bounded operation. No platform defaults,
//! CPU devices, binary loaders or source text supplied by the network.
use pillm_nuc::panel::projection::{FFN, GROUPS, INPUT_BYTES, ROWS};
use std::ffi::{c_char, c_void, CString};
use std::mem::{size_of, size_of_val};
use std::ptr::{null, null_mut};
use std::rc::Rc;

type Id = *mut c_void;
type Status = i32;
type Release = unsafe extern "C" fn(Id) -> Status;
type Result<T> = std::result::Result<T, String>;
const GPU: u64 = 4;
const GUARD: u32 = 0x7fc1_baad;
const SOURCE: &str = include_str!("qw41.cl");
const BYTES: &str = include_str!("dp4a.cl");

#[cfg_attr(target_os = "macos", link(name = "OpenCL", kind = "framework"))]
#[cfg_attr(target_os = "linux", link(name = "OpenCL"))]
unsafe extern "C" {
    fn clGetPlatformIDs(n: u32, p: *mut Id, total: *mut u32) -> Status;
    fn clGetDeviceIDs(platform: Id, kind: u64, n: u32, d: *mut Id, total: *mut u32) -> Status;
    fn clGetDeviceInfo(d: Id, key: u32, n: usize, dst: *mut c_void, bytes: *mut usize) -> Status;
    fn clCreateContext(
        props: *const isize,
        n: u32,
        d: *const Id,
        callback: Option<unsafe extern "C" fn(*const c_char, *const c_void, usize, Id)>,
        data: Id,
        error: *mut Status,
    ) -> Id;
    fn clCreateCommandQueue(context: Id, d: Id, flags: u64, error: *mut Status) -> Id;
    fn clCreateProgramWithSource(
        context: Id,
        n: u32,
        src: *const *const c_char,
        len: *const usize,
        error: *mut Status,
    ) -> Id;
    fn clBuildProgram(
        program: Id,
        n: u32,
        d: *const Id,
        options: *const c_char,
        cb: Option<unsafe extern "C" fn(Id, Id)>,
        data: Id,
    ) -> Status;
    fn clGetProgramBuildInfo(
        p: Id,
        d: Id,
        key: u32,
        n: usize,
        b: *mut c_void,
        bytes: *mut usize,
    ) -> Status;
    fn clCreateKernel(program: Id, name: *const c_char, error: *mut Status) -> Id;
    fn clCreateBuffer(ctx: Id, flags: u64, n: usize, src: *mut c_void, error: *mut Status) -> Id;
    fn clSetKernelArg(k: Id, i: u32, n: usize, arg: *const c_void) -> Status;
    fn clEnqueueWriteBuffer(
        q: Id,
        b: Id,
        wait: u32,
        offset: usize,
        len: usize,
        data: *const c_void,
        n: u32,
        list: *const Id,
        done: *mut Id,
    ) -> Status;
    fn clEnqueueReadBuffer(
        q: Id,
        b: Id,
        wait: u32,
        offset: usize,
        len: usize,
        data: *mut c_void,
        n: u32,
        list: *const Id,
        done: *mut Id,
    ) -> Status;
    fn clEnqueueNDRangeKernel(
        q: Id,
        k: Id,
        dim: u32,
        offset: *const usize,
        global: *const usize,
        local: *const usize,
        n: u32,
        list: *const Id,
        done: *mut Id,
    ) -> Status;
    fn clGetEventProfilingInfo(
        e: Id,
        key: u32,
        n: usize,
        dst: *mut c_void,
        bytes: *mut usize,
    ) -> Status;
    fn clFlush(q: Id) -> Status;
    fn clReleaseEvent(e: Id) -> Status;
    fn clReleaseKernel(k: Id) -> Status;
    fn clReleaseProgram(p: Id) -> Status;
    fn clReleaseMemObject(m: Id) -> Status;
    fn clReleaseCommandQueue(q: Id) -> Status;
    fn clReleaseContext(c: Id) -> Status;
}

fn check(action: &str, s: Status) -> Result<()> {
    if s == 0 {
        Ok(())
    } else {
        Err(format!("{action}: OpenCL error {s}"))
    }
}
struct Handle(Id, Release);
impl Handle {
    fn new(name: &str, id: Id, status: Status, release: Release) -> Result<Self> {
        check(name, status)?;
        if id.is_null() {
            return Err(format!("{name}: missing object"));
        }
        Ok(Self(id, release))
    }
}
impl Drop for Handle {
    fn drop(&mut self) {
        // SAFETY: each non-null handle represents one reference from its constructor.
        unsafe {
            (self.1)(self.0);
        }
    }
}

fn info<const N: usize>(d: Id, key: u32) -> Result<[u8; N]> {
    let mut b = [0u8; N];
    let mut actual = 0;
    // SAFETY: N-byte destination and size output live until the query returns.
    check("device info", unsafe {
        clGetDeviceInfo(d, key, N, b.as_mut_ptr().cast(), &mut actual)
    })?;
    if actual != N {
        return Err(format!("device info {key:#x}: {actual} bytes"));
    }
    Ok(b)
}

fn name(d: Id, key: u32) -> Result<String> {
    let mut b = [0u8; 2048];
    // SAFETY: device name / driver strings are bounded by the supplied size.
    check("device name", unsafe {
        clGetDeviceInfo(d, key, b.len(), b.as_mut_ptr().cast(), null_mut())
    })?;
    let len = b.iter().position(|&x| x == 0).ok_or("missing NUL")?;
    Ok(String::from_utf8_lossy(&b[..len])
        .chars()
        .filter(|c| !c.is_control())
        .collect())
}

fn devices() -> Result<Vec<Id>> {
    let mut platforms = [null_mut(); 16];
    let mut n = 0;
    // SAFETY: arrays match requested sizes, only initialized indices are used.
    check("platforms", unsafe {
        clGetPlatformIDs(16, platforms.as_mut_ptr(), &mut n)
    })?;
    let mut all = Vec::new();
    for &p in &platforms[..n.min(16) as usize] {
        let mut ids = [null_mut(); 16];
        let mut m = 0;
        let rc = unsafe { clGetDeviceIDs(p, GPU, 16, ids.as_mut_ptr(), &mut m) };
        if rc == -1 {
            continue;
        } // CL_DEVICE_NOT_FOUND
        check("GPU devices", rc)?;
        for &d in &ids[..m.min(16) as usize] {
            let kind = u64::from_ne_bytes(info(d, 0x1000)?);
            if kind & GPU == 0 || kind & 2 != 0 {
                continue;
            }
            let vendor = u32::from_ne_bytes(info(d, 0x1001)?);
            let model = name(d, 0x102b)?;
            #[cfg(target_os = "macos")]
            if !model.starts_with("Apple M") {
                continue;
            }
            #[cfg(target_os = "linux")]
            if vendor != 0x8086 {
                continue;
            }
            let fp = u64::from_ne_bytes(info(d, 0x101b)?);
            if fp & 4 == 0 {
                return Err("no round-to-nearest".into());
            }
            for key in [0x1026, 0x1027, 0x1028] {
                if u32::from_ne_bytes(info(d, key)?) != 1 {
                    return Err(format!("GPU property {key:#x} required"));
                }
            }
            println!(
                "GPU name={model:?} vendor={vendor:#x} type={kind:#x} fp={fp:#x} driver={:?}",
                name(d, 0x102d)?
            );
            all.push(d);
        }
    }
    Ok(all)
}

fn buffer(ctx: Id, n: usize, flags: u64, copy: Option<&[u8]>) -> Result<Handle> {
    let mut s = 0;
    let mut src = null_mut();
    if let Some(data) = copy {
        assert_eq!(n, data.len());
        src = data.as_ptr().cast_mut().cast();
    }
    let mode = flags | if copy.is_some() { 1 << 5 } else { 0 };
    // SAFETY: COPY_HOST_PTR completes the copy during construction. The
    // OpenCL signature uses void* even when the bytes are only read.
    let b = unsafe { clCreateBuffer(ctx, mode, n, src, &mut s) };
    Handle::new("buffer", b, s, clReleaseMemObject)
}

#[derive(Clone, Copy, PartialEq, Eq)]
enum Program {
    Head,
    ByteHead,
    Gate,
}

pub struct Compute {
    kernels: Vec<Handle>,
    queue: Handle,
    context: Handle,
    max_alloc: u64,
    mode: Program,
}

impl Compute {
    pub fn new() -> Result<Rc<Self>> {
        Self::create(Program::Head)
    }

    pub fn bytes() -> Result<Rc<Self>> {
        Self::create(Program::ByteHead)
    }

    pub fn gates() -> Result<Rc<Self>> {
        Self::create(Program::Gate)
    }

    fn create(mode: Program) -> Result<Rc<Self>> {
        let list = devices()?;
        if list.len() != 1 {
            return Err(format!(
                "expected exactly one matching hardware GPU, found {}",
                list.len()
            ));
        }
        let d = list[0];
        let max_alloc = u64::from_ne_bytes(info(d, 0x1010)?);
        let cbuf = u64::from_ne_bytes(info(d, 0x1020)?);
        if cbuf < (4 * INPUT_BYTES) as u64 {
            return Err("constant buffer too small".into());
        }
        let mut s = 0;
        // SAFETY: one root device, default platform properties, no callback.
        let id = unsafe { clCreateContext(null(), 1, &d, None, null_mut(), &mut s) };
        let context = Handle::new("context", id, s, clReleaseContext)?;
        // In-order queue. The only property enabled is profiling.
        let q = unsafe { clCreateCommandQueue(id, d, 2, &mut s) };
        let queue = Handle::new("queue", q, s, clReleaseCommandQueue)?;
        let (source, options) = if mode == Program::Gate {
            #[cfg(target_os = "macos")]
            let opts = c"-cl-std=CL1.2 -DPILLM_VERIFY_BYTES=1 -DPILLM_GATE=1";
            #[cfg(target_os = "linux")]
            let opts = c"-cl-std=CL1.2 -DPILLM_GATE=1";
            println!("ALGORITHM gate16");
            (BYTES, opts)
        } else if mode == Program::ByteHead {
            #[cfg(target_os = "macos")]
            {
                println!("ALGORITHM byte-reconstruction");
                (BYTES, c"-cl-std=CL1.2 -DPILLM_VERIFY_BYTES=1")
            }
            #[cfg(target_os = "linux")]
            {
                println!("ALGORITHM integer-dot");
                (BYTES, c"-cl-std=CL1.2")
            }
        } else {
            (SOURCE, c"-cl-std=CL1.2")
        };
        let src = source.as_ptr().cast::<c_char>();
        let len = source.len();
        // SAFETY: embedded source has static storage and a separate length.
        let p = unsafe { clCreateProgramWithSource(id, 1, &src, &len, &mut s) };
        let program = Handle::new("source", p, s, clReleaseProgram)?;
        let rc = unsafe { clBuildProgram(p, 1, &d, options.as_ptr(), None, null_mut()) };
        if rc != 0 {
            let mut log = vec![0u8; 65536];
            unsafe {
                clGetProgramBuildInfo(p, d, 0x1183, log.len(), log.as_mut_ptr().cast(), null_mut());
            }
            let end = log.iter().position(|&c| c == 0).unwrap_or(log.len());
            return Err(format!(
                "build: {rc} {}",
                String::from_utf8_lossy(&log[..end])
            ));
        }
        let mut kernels = Vec::new();
        let symbols: &[&str] = if mode == Program::Gate {
            &["gate16"]
        } else {
            &["head1", "head2", "head3", "head4"]
        };
        for &name in symbols {
            let symbol = CString::new(name).unwrap();
            let k = unsafe { clCreateKernel(program.0, symbol.as_ptr(), &mut s) };
            kernels.push(Handle::new("kernel", k, s, clReleaseKernel)?);
        }
        Ok(Rc::new(Self {
            kernels,
            queue,
            context,
            max_alloc,
            mode,
        }))
    }

    pub fn upload(self: &Rc<Self>, w: &[u8]) -> Result<Projection> {
        let rows = w.len() / (20 * GROUPS);
        if rows == 0
            || (self.mode == Program::Gate && rows != FFN)
            || rows > ROWS
            || rows % 16 != 0
            || w.len() != rows * 20 * GROUPS
            || w.len() as u64 > self.max_alloc
        {
            return Err("invalid projection dimensions or insufficient allocation".into());
        }
        let ctx = self.context.0;
        let capacity = if self.mode == Program::Gate { 16 } else { 4 };
        Ok(Projection {
            w: buffer(ctx, w.len(), 4, Some(w))?,
            x: buffer(ctx, capacity * INPUT_BYTES, 4, None)?,
            y: buffer(ctx, 4 * (capacity * rows + 2), 1, None)?,
            rows,
            scratch: vec![0; capacity * rows + 2],
            planes: vec![0; capacity * INPUT_BYTES],
            compute: self.clone(),
        })
    }
}

pub struct Projection {
    compute: Rc<Compute>,
    w: Handle,
    x: Handle,
    y: Handle,
    rows: usize,
    scratch: Vec<u32>,
    planes: Vec<u8>,
}
pub struct Pending<'p> {
    op: &'p mut Projection,
    event: Handle,
    words: usize,
}

fn arg<T>(k: Id, index: u32, v: &T) -> Result<()> {
    // SAFETY: OpenCL copies each scalar or cl_mem handle before returning.
    check("kernel argument", unsafe {
        clSetKernelArg(k, index, size_of::<T>(), std::ptr::from_ref(v).cast())
    })
}
impl Projection {
    pub fn start(&mut self, x: &[u8], first: usize, count: usize) -> Result<Pending<'_>> {
        let width = x.len() / INPUT_BYTES;
        let gate = self.compute.mode == Program::Gate;
        if (gate && (width != 16 || first != 0 || count != FFN))
            || (!gate && !(1..=4).contains(&width))
            || x.len() != width * INPUT_BYTES
            || count == 0
            || first > self.rows
            || count > self.rows - first
        {
            return Err("invalid input or row range".into());
        }
        let x = if self.compute.mode != Program::Head {
            let converted = &mut self.planes[..x.len()];
            super::planes::prepare(x, converted);
            &*converted
        } else {
            x
        };
        let words = width * count + 2;
        let q = self.compute.queue.0;
        let k = self.compute.kernels[if gate { 0 } else { width - 1 }].0;
        let size = if gate {
            4 * count
        } else {
            count.next_multiple_of(64)
        };
        // SAFETY: the host input is copied synchronously. The remaining commands
        // keep references to OpenCL-owned buffers only. The kernel bounds all
        // three indices using first, count and the fixed width of the entry.
        unsafe {
            check(
                "input",
                clEnqueueWriteBuffer(
                    q,
                    self.x.0,
                    1,
                    0,
                    x.len(),
                    x.as_ptr().cast(),
                    0,
                    null(),
                    null_mut(),
                ),
            )?;
            // Use explicit host bytes for both sentinels and the poison.
            // The tested Apple driver did not preserve the FillBuffer pattern.
            self.scratch[..words].fill(GUARD);
            check(
                "poison",
                clEnqueueWriteBuffer(
                    q,
                    self.y.0,
                    1,
                    0,
                    words * 4,
                    self.scratch.as_ptr().cast(),
                    0,
                    null(),
                    null_mut(),
                ),
            )?;
        }
        arg(k, 0, &self.w.0)?;
        arg(k, 1, &self.x.0)?;
        arg(k, 2, &self.y.0)?;
        arg(k, 3, &(first as u32))?;
        arg(k, 4, &(count as u32))?;
        let mut e = null_mut();
        let rc =
            unsafe { clEnqueueNDRangeKernel(q, k, 1, null(), &size, null(), 0, null(), &mut e) };
        let event = Handle::new("dispatch", e, rc, clReleaseEvent)?;
        check("flush", unsafe { clFlush(q) })?;
        Ok(Pending {
            op: self,
            event,
            words,
        })
    }
}

impl Pending<'_> {
    pub fn finish(self, dst: &mut [f32]) -> Result<u64> {
        if self.words != dst.len() + 2 {
            return Err("incorrect readback size".into());
        }
        let op = self.op;
        let buf = &mut op.scratch[..self.words];
        // SAFETY: blocking read on the same in-order queue as the dispatch.
        check("readback", unsafe {
            clEnqueueReadBuffer(
                op.compute.queue.0,
                op.y.0,
                1,
                0,
                size_of_val(buf),
                buf.as_mut_ptr().cast(),
                0,
                null(),
                null_mut(),
            )
        })?;
        if buf[0] != GUARD || buf[buf.len() - 1] != GUARD {
            return Err(format!(
                "output bounds: expected={GUARD:08x}, first={:08x} last={:08x} first_result={:08x}",
                buf[0],
                buf[buf.len() - 1],
                buf[1]
            ));
        }
        for (v, &bits) in dst.iter_mut().zip(&buf[1..buf.len() - 1]) {
            *v = f32::from_bits(bits);
            if !v.is_finite() {
                return Err("unwritten or nonfinite output".into());
            }
        }
        let stamp = |key| {
            let mut time = 0u64;
            check("event timestamp", unsafe {
                clGetEventProfilingInfo(
                    self.event.0,
                    key,
                    8,
                    std::ptr::from_mut(&mut time).cast(),
                    null_mut(),
                )
            })?;
            Ok::<_, String>(time)
        };
        let (start, end) = (stamp(0x1282)?, stamp(0x1283)?);
        end.checked_sub(start)
            .filter(|&x| x != 0)
            .ok_or("invalid GPU event duration".into())
    }
}

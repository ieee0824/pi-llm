//! QPU GEMV directly from the packed banks. No references to a running
//! job's output survive the next submission. The model is read-only.
use super::*;
use crate::sfm::pack;

extern "C" {
    fn hal_q_submit_direct(
        head: *const u8,
        tail: *const u8,
        head_bytes: u32,
        scales: *const f32,
        x: *const f32,
        m: u32,
        k: u32,
        group: u32,
        n: u32,
        stride: u32,
        jobs: *const pack::Jobs,
    ) -> u32;
}

#[cfg(feature = "scale-ahead")]
pub(super) fn prepare(file: &[u8], f: &Frame, scales: &mut Scales) {
    let ([_, _, bytes], plane) = pack::direct_parts(file, f);
    crate::sfm::scales::fill(&mut scales.0[..f.m * f.stride()], bytes, plane);
}

pub(super) fn launch(
    file: &[u8],
    _dec: &Decoder,
    scales: &mut Scales,
    f: &Frame,
    n: usize,
    x: &[f32],
    k: usize,
    kept: Option<&[f32]>,
    #[cfg(feature = "input-reuse")] reuse_input: bool,
) -> u32 {
    assert!(f.col + f.k <= k && x.len() >= n * k);
    let ([head, tail, _], _) = pack::direct_parts(file, f);
    assert_eq!(head.len() + tail.len(), f.m * f.k / 2);
    assert_eq!(head.len() % (8 * f.k), 0);
    assert_eq!(tail.len() % (8 * f.k), 0);
    #[cfg(not(feature = "scale-ahead"))]
    for i in 0..f.m * f.stride() {
        scales.0[i] = _dec.scale(i);
    }
    // Until wait() completes, the only ARM writes are to the spare
    // decoder's scale planes. Neither bank nor the active scales change.
    let workers = if cfg!(feature = "workers-12") {
        12
    } else if cfg!(feature = "workers-10") {
        10
    } else {
        8
    };
    let jobs = pack::jobs(f.m, workers);
    #[cfg(feature = "input-reuse")]
    let jobs = pack::Jobs {
        reuse_input: reuse_input as u32,
        ..jobs
    };
    let data = kept.unwrap_or(&scales.0);
    assert!(data.len() >= f.m * f.stride());
    unsafe {
        hal_q_submit_direct(
            head.as_ptr(),
            tail.as_ptr(),
            head.len() as u32,
            data.as_ptr(),
            x[f.col..].as_ptr(),
            f.m as u32,
            f.k as u32,
            f.group() as u32,
            n as u32,
            k as u32,
            &jobs,
        )
    }
}

fn wait(e: u32, n: usize, dst: &mut [u32], compare: bool) -> Result<(), &'static str> {
    let e = if e == 0 { unsafe { hal_q_wait() } } else { e };
    if e != 0 {
        fail(e);
        return Err("direct-submit");
    }
    let p = unsafe { hal_q_output(n as u32) };
    if p.is_null() {
        fail(13);
        return Err("direct-output");
    }
    let values = unsafe { slice::from_raw_parts(p, n) };
    for (r, v) in dst[..n].iter_mut().zip(values) {
        if !v.is_finite() || (compare && *r != v.to_bits()) {
            fail(15);
            return Err("direct-mismatch");
        }
        *r = v.to_bits();
    }
    Ok(())
}

// Full-frame CPU references are done. Prepare the second set of scales
// after the final write to the main decoder, leaving the first D bytes
// free for the embedding row. Compare to scalar BF16 expansion, including
// the compact scale-plane format. Never mark the cache ready from here.
#[cfg(feature = "scale-banks")]
pub(super) fn prepare_extra(p: &mut Projector, file: &[u8]) -> Result<(), &'static str> {
    use crate::sfm::cache::extra;
    for f in &FRAMES[crate::EMB_FRAMES..] {
        if extra::slot(f).is_none() {
            continue;
        }
        if usb::cancelled() {
            return Err("dropped");
        }
        prepare(file, f, &mut p.pipe.scales);
        extra::save(&mut p.dec, f, &p.pipe.scales.0);
        pack::load_scales(&mut p.dec, file, f);
        let stored = extra::read(&p.dec, f).ok_or("extra-cache")?;
        if stored
            .iter()
            .enumerate()
            .any(|(i, x)| x.to_bits() != p.dec.scale(i).to_bits())
        {
            return Err("extra-cache");
        }
    }
    Ok(())
}

// Exercise every split, every QPU, all output rows and the final partial
// group. The classic kernel and the new kernel must give identical bits.
// Over a half MiB of scratch: keep it on this leaf's stack during self-test.
#[inline(never)]
pub(super) fn check_all(
    p: &mut Projector,
    file: &[u8],
    out: &mut impl Write,
) -> Result<(usize, usize), &'static str> {
    let mut x = [0.0f32; 16 * 4480];
    for (i, value) in x.iter_mut().enumerate() {
        *value = ((i * 71 + i / 13 + 31) % 251) as f32 * (1. / 128.) - 0.9375;
    }
    let mut bits = [0u32; 4096 * 16];
    let (mut cases, mut count) = (0, 0);
    for (i, f) in FRAMES.iter().enumerate().skip(crate::EMB_FRAMES) {
        if f.g == 0 {
            continue;
        }
        if usb::cancelled() {
            return Err("dropped");
        }
        let n = if cfg!(feature = "pair-q4") && cases < 15 {
            // Include every even batch and every padded odd tail, with
            // full-width and sliced input rows covered by the first layers.
            cases + 2
        } else {
            match i {
                26 | 35 | 338 => 16,
                28 | 36 | 143 => 3,
                _ => 1,
            }
        };
        let k = if f.col != 0 { 4480 } else { f.k };
        if f.k == 4096 {
            p.dec.load_pitched(file, f);
        } else {
            p.dec.load(file, f);
        }
        let e = submit(&p.dec, &mut p.pipe.scales, f, n, &x, k, f.m);
        wait(e, f.m * n, &mut bits, false)?;
        #[cfg(not(feature = "scale-ahead"))]
        pack::load_scales(&mut p.pipe.other, file, f);
        #[cfg(feature = "scale-ahead")]
        prepare(file, f, &mut p.pipe.scales);
        #[cfg(feature = "scale-cache")]
        let (decoder, kept) = (
            &p.dec,
            crate::sfm::cache::save(&mut p.pipe.other, f, &p.pipe.scales.0),
        );
        #[cfg(not(feature = "scale-cache"))]
        let (decoder, kept) = (&p.pipe.other, None);
        let e = launch(
            file,
            decoder,
            &mut p.pipe.scales,
            f,
            n,
            &x,
            k,
            kept,
            #[cfg(feature = "input-reuse")]
            false,
        );
        if let Err(e) = wait(e, f.m * n, &mut bits, true) {
            let _ = write!(out, "MISMATCH frame={i} direct=1\r\n");
            return Err(e);
        }
        cases += 1;
        count += f.m * n;
        if cases % 16 == 0 || cases == 265 {
            let _ = write!(out, "Q4CHECK {cases} 265\r\n");
        }
    }
    if cases != 265 {
        return Err("direct-coverage");
    }
    #[cfg(feature = "scale-banks")]
    prepare_extra(p, file)?;
    #[cfg(feature = "scale-cache")]
    p.pipe.cache.verified();
    Ok((cases, count))
}

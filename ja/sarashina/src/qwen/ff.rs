//! Split the two FFN projections at their final complete 768-row panel.
//! The two 256-row suffixes share one input and one checked submission.
use super::{copy_checked, hal_q_output, usb, Matrix, D, F};

#[cfg(feature = "qwen-row-spill")]
core::arch::global_asm!(include_str!("spill.S"), options(raw));

const MAIN: usize = 4608;
const END: usize = F - MAIN;
const _: () = assert!(D == 896 && END == 256);

fn finish(gate: &mut [f32], up: &[f32], start: usize, rows: usize) {
    for (g, u) in gate.chunks_exact_mut(F).zip(up.chunks_exact(F)) {
        crate::net::activate_slice(&mut g[start..][..rows]);
        crate::net::combine::<true>(&mut g[start..][..rows], &u[start..][..rows]);
    }
}

#[cfg(feature = "qwen-widths")]
fn stop_count(slot: usize, n: usize) {
    let mut c = [0; 15];
    unsafe {
        if super::hal_q_count_stop(c.as_mut_ptr()) != 0 {
            super::add_width(slot, n, &c);
        }
    }
}

impl Matrix<'_> {
    // The tail uses the existing raw input ABI. Prepare the main panel
    // while it runs. The two outputs occupy independent ranges and the
    // first gpu() always waits, including on a USB cancellation.
    #[cfg(all(feature = "qwen-row-stage", not(feature = "qwen-row-up")))]
    pub(super) fn staged_down(self, x: &[f32], y: &mut [f32]) -> Result<(), u32> {
        extern "C" {
            fn hal_q_stage_down(x: *const f32, n: u32);
        }
        let n = x.len() / F;
        assert!(n == 1 || n == 2);
        assert_eq!((self.rows, self.cols, self.panel), (D, F, 768));
        assert_eq!((x.len(), y.len()), (n * F, n * D));
        #[cfg(feature = "qwen-row-spill")]
        if n == 2 {
            return self.spilled_down(x, y);
        }
        self.rows(768, D - 768)
            .gpu(x, n, &mut y[768..], D, false, || unsafe {
                hal_q_stage_down(x.as_ptr(), n as u32)
            })?;
        crate::service();
        if usb::cancelled() {
            return Ok(());
        }
        self.rows(0, 768).gpu(x, n, y, D, true, || {})
    }

    // Consume [0..256) as checked prefixes and [2048..14336) as
    // products. Only [0..1536) is reused by the overlapping main job.
    #[cfg(feature = "qwen-row-spill")]
    fn spilled_down(self, x: &[f32], y: &mut [f32]) -> Result<(), u32> {
        extern "C" {
            fn hal_q_spill(codes: *const u8, x: *const f32) -> u32;
            fn hal_q_stage_down(x: *const f32, n: u32);
            fn qw_merge_spill(y: *mut f32, products: *const f32);
        }
        const OFFSET: usize = 2048;
        const LEN: usize = D - 768;
        const _: () = assert!(OFFSET >= 2 * 768 && LEN == 128 && F == 4864);
        let tail = self.rows(768, LEN);
        #[cfg(feature = "qwen-counters")]
        let mut last = super::stamp();
        #[cfg(feature = "qwen-counters")]
        unsafe {
            super::hal_q_count_start()
        };
        let e = unsafe { hal_q_spill(tail.codes.as_ptr(), x.as_ptr()) };
        if e != 0 {
            return Err(e);
        }
        #[cfg(feature = "qwen-counters")]
        super::record(8, &mut last);
        unsafe { hal_q_stage_down(x.as_ptr(), 2) };
        #[cfg(feature = "qwen-counters")]
        super::record(9, &mut last);
        let e = unsafe { super::hal_q_wait() };
        #[cfg(feature = "qwen-counters")]
        tail.count_job::<false>(2);
        if e != 0 {
            return Err(e);
        }
        #[cfg(feature = "qwen-counters")]
        super::record(10, &mut last);
        let ptr = unsafe { hal_q_output((OFFSET + 2 * LEN * 48) as u32) };
        if ptr.is_null() {
            return Err(13);
        }
        #[cfg(feature = "qwen-counters")]
        super::record(11, &mut last);
        {
            let prefix = unsafe { core::slice::from_raw_parts(ptr, 2 * LEN) };
            for (src, dst) in prefix.chunks_exact(LEN).zip(y.chunks_exact_mut(D)) {
                if !copy_checked(src, &mut dst[768..]) {
                    return Err(14);
                }
            }
        }
        #[cfg(feature = "qwen-counters")]
        super::record(12, &mut last);
        crate::service();
        if usb::cancelled() {
            return Ok(());
        }
        let products = unsafe { ptr.add(OFFSET) };
        self.rows(0, 768).gpu_op::<false, false>(
            x,
            2,
            y,
            D,
            true,
            #[cfg(feature = "qwen-ping")]
            None,
            |dst| unsafe { qw_merge_spill(dst.as_mut_ptr().add(768), products) },
        )?;
        // Invalid products, including an untouched poison lane, propagate
        // through VADD. Always wait for the main job before returning.
        if y.chunks_exact(D)
            .any(|p| p[768..].iter().any(|v| !v.is_finite()))
        {
            return Err(14);
        }
        Ok(())
    }

    #[cfg(feature = "qwen-row-spill")]
    pub(super) fn check_spill(self, x: &[f32], y: &mut [f32]) -> Result<(), u32> {
        let mut reference = [0f32; 256];
        self.rows(768, 128)
            .gpu(x, 2, &mut reference, 128, false, || {})?;
        if usb::cancelled() {
            return Err(16);
        }
        self.staged_down(x, y)?;
        if usb::cancelled() {
            return Err(16);
        }
        for (a, b) in reference.chunks_exact(128).zip(y.chunks_exact(D)) {
            if a.iter()
                .zip(&b[768..])
                .any(|(u, v)| u.to_bits() != v.to_bits())
            {
                return Err(15);
            }
        }
        Ok(())
    }

    #[cfg(feature = "qwen-cross")]
    fn tails(self, up: Self, x: &[f32], gate: &mut [f32], out: &mut [f32]) -> Result<(), u32> {
        extern "C" {
            fn hal_q_cross(g: *const u8, u: *const u8, x: *const f32, n: u32) -> u32;
        }
        let n = x.len() / D;
        assert!(((1..=2).contains(&n) || super::three(n)) && x.len() == n * D);
        assert_eq!((self.panel, up.panel), (MAIN, MAIN));
        assert_eq!((gate.len(), out.len()), (n * F, n * F));
        let g = self.rows(MAIN, END);
        let u = up.rows(MAIN, END);
        #[cfg(feature = "qwen-widths")]
        unsafe {
            super::hal_q_count_start()
        };
        let err = unsafe { hal_q_cross(g.codes.as_ptr(), u.codes.as_ptr(), x.as_ptr(), n as u32) };
        #[cfg(feature = "qwen-widths")]
        stop_count(10, n);
        if err != 0 {
            return Err(err);
        }
        let len = 2 * END * n;
        let ptr = unsafe { hal_q_output(len as u32) };
        if ptr.is_null() {
            return Err(13);
        }
        // No new DMA submission while the result slice is live.
        let result = unsafe { core::slice::from_raw_parts(ptr, len) };
        for (i, vals) in result.chunks_exact(2 * END).enumerate() {
            let start = i * F + MAIN;
            if !copy_checked(&vals[..END], &mut gate[start..][..END])
                || !copy_checked(&vals[END..], &mut out[start..][..END])
            {
                return Err(14);
            }
        }
        Ok(())
    }

    // Start one job for a matching range of complete panels, optionally
    // processing a disjoint previous range on the ARM while DMA runs.
    #[cfg(feature = "qwen-paired-ff")]
    fn twin(
        self,
        up: Self,
        x: &[f32],
        gate: &mut [f32],
        out: &mut [f32],
        first: usize,
    ) -> Result<(), u32> {
        extern "C" {
            fn hal_q_twin(
                g: *const u8,
                u: *const u8,
                x: *const f32,
                n: u32,
                blocks: u32,
                reuse: u32,
            ) -> u32;
        }
        let n = x.len() / D;
        assert!((1..=2).contains(&n) && x.len() == n * D);
        assert_eq!((self.pitch, up.pitch), (768, 768));
        assert_eq!((self.panel, up.panel), (self.rows, self.rows));
        assert!(self.rows > 0 && self.rows <= MAIN && self.rows % 768 == 0 && self.rows == up.rows);
        assert!(
            first + self.rows <= MAIN
                && first % self.rows == 0
                && gate.len() == n * F
                && out.len() == n * F
        );
        #[cfg(feature = "qwen-widths")]
        unsafe {
            super::hal_q_count_start()
        };
        let err = unsafe {
            hal_q_twin(
                self.codes.as_ptr(),
                up.codes.as_ptr(),
                x.as_ptr(),
                n as u32,
                (self.rows / 768) as u32,
                (first != 0) as u32,
            )
        };
        if err != 0 {
            return Err(err);
        }
        if first != 0 {
            finish(gate, out, first - self.rows, self.rows);
        }
        let err = unsafe { super::hal_q_wait() };
        #[cfg(feature = "qwen-widths")]
        stop_count(11, n);
        if err != 0 {
            return Err(err);
        }
        let len = 2 * self.rows * n;
        let ptr = unsafe { hal_q_output(len as u32) };
        if ptr.is_null() {
            return Err(13);
        }
        let result = unsafe { core::slice::from_raw_parts(ptr, len) };
        for (col, vals) in result.chunks_exact(2 * self.rows).enumerate() {
            for (tile, pair) in vals.chunks_exact(1536).enumerate() {
                let start = col * F + first + tile * 768;
                if !copy_checked(&pair[..768], &mut gate[start..][..768])
                    || !copy_checked(&pair[768..], &mut out[start..][..768])
                {
                    return Err(14);
                }
            }
        }
        Ok(())
    }

    pub(crate) fn joint_ff(
        self,
        up: Self,
        x: &[f32],
        gate: &mut [f32],
        out: &mut [f32],
    ) -> Result<(), u32> {
        crate::service();
        if usb::cancelled() {
            return Ok(());
        }
        #[cfg(feature = "qwen-paired-ff")]
        {
            let rows = if cfg!(feature = "qwen-ff1") {
                768
            } else if cfg!(feature = "qwen-ff2") {
                1536
            } else if cfg!(feature = "qwen-ff3") {
                2304
            } else {
                MAIN
            };
            for first in (0..MAIN).step_by(rows) {
                self.rows(first, rows)
                    .twin(up.rows(first, rows), x, gate, out, first)?;
                crate::service();
                if usb::cancelled() {
                    return Ok(());
                }
            }
            finish(gate, out, MAIN - rows, rows);
            if usb::cancelled() {
                return Ok(());
            }
        }
        #[cfg(feature = "qwen-cross")]
        {
            self.tails(up, x, gate, out)?;
            if !cfg!(feature = "qwen-overlap-ff") || cfg!(feature = "qwen-paired-ff") {
                finish(gate, out, MAIN, END);
            }
            crate::service();
            if usb::cancelled() {
                return Ok(());
            }
        }
        #[cfg(all(feature = "qwen-cross", feature = "qwen-paired-ff"))]
        return Ok(());
        #[cfg(all(feature = "qwen-stage-ff", not(feature = "qwen-paired-ff")))]
        {
            let n = x.len() / D;
            let mut bank = core::ptr::null();
            self.rows(0, MAIN).gpu_op::<false, false>(
                x,
                n,
                gate,
                F,
                true,
                Some((2, &mut bank)),
                |g| finish(g, out, MAIN, END),
            )?;
            crate::service();
            if usb::cancelled() {
                return Ok(());
            }
            let mut valid = true;
            up.rows(0, MAIN)
                .gpu_op::<true, { cfg!(feature = "qwen-gate-run") }>(
                    x,
                    n,
                    gate,
                    F,
                    true,
                    None,
                    |g| {
                        // The completed gate occupies bank 2; up is writing only
                        // to the disjoint default bank. Do not retain this slice.
                        let data = unsafe { core::slice::from_raw_parts(bank, n * MAIN) };
                        for (src, dst) in data.chunks_exact(MAIN).zip(g.chunks_exact_mut(F)) {
                            #[cfg(feature = "qwen-gate-run")]
                            let ok = crate::net::activate_from(src, &mut dst[..MAIN]);
                            #[cfg(not(feature = "qwen-gate-run"))]
                            let ok = copy_checked(src, &mut dst[..MAIN]);
                            if !ok {
                                valid = false;
                                dst[..MAIN].fill(0.);
                            }
                            #[cfg(feature = "qwen-gate-run")]
                            crate::service();
                        }
                    },
                )?;
            if valid {
                Ok(())
            } else {
                Err(14)
            }
        }
        #[cfg(not(any(
            feature = "qwen-stage-ff",
            all(feature = "qwen-cross", feature = "qwen-paired-ff")
        )))]
        {
            let n = x.len() / D;
            let (start, rows) = if cfg!(feature = "qwen-paired-ff") {
                (MAIN, END)
            } else {
                (0, MAIN)
            };
            self.rows(start, rows).gpu_op::<false, false>(
                x,
                n,
                &mut gate[start..],
                F,
                true,
                #[cfg(feature = "qwen-ping")]
                None,
                |g| {
                    if cfg!(feature = "qwen-overlap-ff") && start == 0 {
                        finish(g, out, MAIN, END);
                    }
                },
            )?;
            crate::service();
            if usb::cancelled() {
                return Ok(());
            }
            up.rows(start, rows).gpu_op::<true, false>(
                x,
                n,
                &mut gate[start..],
                F,
                true,
                #[cfg(feature = "qwen-ping")]
                None,
                |_| {},
            )
        }
    }

    // As for joined_down and rank, fail closed on any mismatch without
    // changing the QCHECK/QPASS count of standard projection shapes.
    pub(super) fn check_joint(
        self,
        up: Self,
        x: &[f32],
        y: &mut [f32],
        worst: &mut f32,
    ) -> Result<(), u32> {
        #[cfg(feature = "qwen-depth3")]
        super::with_three(|| self.check_rows(up, x, y, worst, 3))?;
        for n in [1, 2] {
            self.check_rows(up, x, y, worst, n)?;
        }
        Ok(())
    }

    fn check_rows(
        self,
        up: Self,
        x: &[f32],
        y: &mut [f32],
        worst: &mut f32,
        n: usize,
    ) -> Result<(), u32> {
        let (gate, out) = y[..2 * n * F].split_at_mut(n * F);
        #[cfg(feature = "qwen-cross")]
        self.tails(up, &x[..n * D], gate, out)?;
        #[cfg(feature = "qwen-paired-ff")]
        self.rows(0, MAIN)
            .twin(up.rows(0, MAIN), &x[..n * D], gate, out, 0)?;
        for (mat, values) in [(self, &*gate), (up, &*out)] {
            for (a, col) in values.chunks_exact(F).enumerate() {
                let main = if cfg!(feature = "qwen-paired-ff") {
                    MAIN
                } else {
                    0
                };
                let end = if cfg!(feature = "qwen-cross") {
                    F
                } else {
                    MAIN
                };
                for row in (0..main)
                    .step_by(16)
                    .map(|r| r + (r / 16) % 16)
                    .chain(MAIN..end)
                {
                    let want = mat.dot(row, &x[a * D..][..D]);
                    let rel = (want - col[row]).abs() / (1. + want.abs());
                    if !rel.is_finite() || rel > 0.0002 {
                        return Err(15);
                    }
                    *worst = worst.max(rel);
                }
            }
            crate::service();
        }
        // Check exact output of the entire schedule, including reading
        // bank two while the first is the destination. Obtain reference
        // gate and up through independent, ordinary QPU submissions.
        let (expected, rest) = y.split_at_mut(n * F);
        let (gate, scratch) = rest[..2 * n * F].split_at_mut(n * F);
        let input = &x[..n * D];
        for (base, size) in [(0, MAIN), (MAIN, END)] {
            // Compare the three-position case with three independent
            // one-position projections rather than the same kernel.
            let width = if n == 3 { 1 } else { n };
            for a in (0..n).step_by(width) {
                let src = &input[a * D..][..width * D];
                self.rows(base, size).gpu(
                    src,
                    width,
                    &mut expected[a * F + base..],
                    F,
                    false,
                    || {},
                )?;
                up.rows(base, size).gpu(
                    src,
                    width,
                    &mut scratch[a * F + base..],
                    F,
                    false,
                    || {},
                )?;
            }
        }
        finish(expected, scratch, 0, F);
        gate.fill(f32::NAN);
        scratch.fill(f32::NAN);
        self.joint_ff(up, input, gate, scratch)?;
        if usb::cancelled() {
            return Err(16);
        }
        if gate
            .iter()
            .zip(expected)
            .any(|(a, b)| !a.is_finite() || a.to_bits() != b.to_bits())
        {
            return Err(15);
        }
        Ok(())
    }
}

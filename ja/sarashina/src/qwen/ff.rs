//! Split the two FFN projections at their final complete 768-row panel.
//! The two 256-row suffixes share one input and one checked submission.
use super::{copy_checked, hal_q_output, usb, Matrix, D, F};

#[cfg(feature = "qwen-row-spill")]
core::arch::global_asm!(include_str!("spill.S"), options(raw));

const MAIN: usize = 4608;
const END: usize = F - MAIN;
const _: () = assert!(D == 896 && END == 256);

#[cfg(all(feature = "qwen-feed", not(feature = "qwen-feed-tile")))]
core::arch::global_asm!(include_str!("feed.S"), options(raw));
#[cfg(feature = "qwen-panel-reg")]
core::arch::global_asm!(".set FEED_SPAN,1", include_str!("feed.S"), options(raw));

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
    #[cfg(feature = "qwen-solo")]
    pub(super) fn solo_down<const ADD: bool>(self, x: &[f32], y: &mut [f32]) -> Result<(), u32> {
        extern "C" {
            fn hal_q_solo_down(main: *const u8, x: *const f32) -> u32;
        }
        assert_eq!(
            (self.rows, self.cols, self.panel, self.pitch),
            (D, F, 768, 768)
        );
        assert_eq!((x.len(), y.len()), (F, D));
        let e = unsafe { hal_q_solo_down(self.codes.as_ptr(), x.as_ptr()) };
        if e != 0 {
            return Err(e);
        }
        let ptr = unsafe { hal_q_output(D as u32) };
        if ptr.is_null() {
            return Err(13);
        }
        if !receive::<ADD>(unsafe { core::slice::from_raw_parts(ptr, D) }, y) {
            return Err(14);
        }
        Ok(())
    }

    #[cfg(feature = "qwen-solo")]
    pub(super) fn check_solo_down(self, x: &[f32], y: &mut [f32]) -> Result<(), u32> {
        let (expected, new) = y[..2 * D].split_at_mut(D);
        self.rows(768, 128)
            .gpu(x, 1, &mut expected[768..], D, false, || {})?;
        self.rows(0, 768).gpu(x, 1, expected, D, false, || {})?;
        new.fill(f32::NAN);
        self.solo_down::<false>(x, new)?;
        if expected
            .iter()
            .zip(new)
            .any(|(a, b)| !b.is_finite() || a.to_bits() != b.to_bits())
        {
            return Err(15);
        }
        Ok(())
    }

    #[cfg(any(feature = "qwen-chain-down", feature = "qwen-prefix"))]
    pub(super) fn chain_down<const ADD: bool>(
        self,
        x: &[f32],
        y: &mut [f32],
        _fed: bool,
    ) -> Result<(), u32> {
        extern "C" {
            fn hal_q_chain_down(main: *const u8, x: *const f32) -> u32;
            #[cfg(all(feature = "qwen-prefix", feature = "qwen-feed"))]
            fn hal_q_prefix_fed(main: *const u8, x: *const f32) -> u32;
        }
        assert_eq!(
            (self.rows, self.cols, self.panel, self.pitch),
            (D, F, 768, 768)
        );
        assert_eq!((x.len(), y.len()), (2 * F, 2 * D));
        #[cfg(all(feature = "qwen-prefix", feature = "qwen-feed"))]
        let run = if _fed {
            hal_q_prefix_fed
        } else {
            hal_q_chain_down
        };
        #[cfg(not(all(feature = "qwen-prefix", feature = "qwen-feed")))]
        let run = hal_q_chain_down;
        let err = unsafe { run(self.codes.as_ptr(), x.as_ptr()) };
        if err != 0 {
            return Err(err);
        }
        let ptr = unsafe { hal_q_output((2 * D) as u32) };
        if ptr.is_null() {
            return Err(13);
        }
        // One checked DMA block. Only the first eight workers emit tails.
        let (body, edge) = unsafe { core::slice::from_raw_parts(ptr, 2 * D) }.split_at(2 * 768);
        for ((dst, main), tail) in y
            .chunks_exact_mut(D)
            .zip(body.chunks_exact(768))
            .zip(edge.chunks_exact(128))
        {
            if !receive::<ADD>(main, &mut dst[..768]) || !receive::<ADD>(tail, &mut dst[768..]) {
                return Err(14);
            }
        }
        Ok(())
    }

    #[cfg(any(feature = "qwen-chain-down", feature = "qwen-prefix"))]
    pub(super) fn check_chain_down(self, x: &[f32], y: &mut [f32]) -> Result<(), u32> {
        let (expected, new) = y[..4 * D].split_at_mut(2 * D);
        self.rows(768, 128)
            .gpu(x, 2, &mut expected[768..], D, false, || {})?;
        self.rows(0, 768).gpu(x, 2, expected, D, false, || {})?;
        new.fill(f32::NAN);
        self.chain_down::<false>(x, new, false)?;
        if expected
            .iter()
            .zip(new)
            .any(|(a, b)| !b.is_finite() || a.to_bits() != b.to_bits())
        {
            return Err(15);
        }
        Ok(())
    }

    #[cfg(feature = "qwen-chain-gate")]
    fn chain_gate(self, up: Self, x: &[f32], gate: &mut [f32], out: &mut [f32]) -> Result<(), u32> {
        extern "C" {
            fn hal_q_chain_gate(g: *const u8, u: *const u8, x: *const f32) -> u32;
        }
        for m in [self, up] {
            assert_eq!((m.rows, m.cols, m.panel, m.pitch), (F, D, MAIN, 1536));
        }
        assert_eq!((x.len(), gate.len(), out.len()), (2 * D, 2 * F, 2 * F));
        let err = unsafe { hal_q_chain_gate(self.codes.as_ptr(), up.codes.as_ptr(), x.as_ptr()) };
        if err != 0 {
            return Err(err);
        }
        const N: usize = 2 * (MAIN + 2 * END);
        let ptr = unsafe { hal_q_output(N as u32) };
        if ptr.is_null() {
            return Err(13);
        }
        let (body, edges) = unsafe { core::slice::from_raw_parts(ptr, N) }.split_at(2 * MAIN);
        for (i, dst) in gate.chunks_exact_mut(F).enumerate() {
            let offset = i * 2 * END;
            if !copy_checked(&body[i * MAIN..][..MAIN], &mut dst[..MAIN])
                || !copy_checked(&edges[offset..][..END], &mut dst[MAIN..])
                || !copy_checked(
                    &edges[offset + END..][..END],
                    &mut out[i * F + MAIN..][..END],
                )
            {
                return Err(14);
            }
        }
        crate::service();
        if usb::cancelled() {
            return Ok(());
        }
        // The prepared input is still current. Reuse only within this
        // pair, and complete the independent 256-row suffix during up.
        up.rows(0, MAIN).gpu_op::<true, false>(
            x,
            2,
            gate,
            F,
            true,
            #[cfg(feature = "qwen-ping")]
            None,
            |g| finish(g, out, MAIN, END),
        )
    }

    // As with down, run the raw tail while preparing the paired input.
    // The two sets of output rows have no dependencies on each other.
    #[cfg(feature = "qwen-fold-o")]
    pub(super) fn staged_o(self, x: &[f32], y: &mut [f32]) -> Result<(), u32> {
        extern "C" {
            fn hal_q_stage_o(x: *const f32);
        }
        assert_eq!(
            (self.rows, self.cols, self.panel, self.pitch),
            (D, D, 768, 768)
        );
        assert_eq!((x.len(), y.len()), (2 * D, 2 * D));
        self.rows(768, D - 768)
            .gpu(x, 2, &mut y[768..], D, false, || unsafe {
                hal_q_stage_o(x.as_ptr())
            })?;
        crate::service();
        if usb::cancelled() {
            return Ok(());
        }
        self.rows(0, 768).gpu(x, 2, y, D, true, || {})
    }

    // The tail uses the existing raw input ABI. Prepare the main panel
    // while it runs. The two outputs occupy independent ranges and the
    // first gpu() always waits, including on a USB cancellation.
    #[cfg(all(feature = "qwen-row-stage", not(feature = "qwen-row-up")))]
    pub(super) fn staged_down(self, x: &[f32], y: &mut [f32]) -> Result<(), u32> {
        self.down_reuse(x, y, false)
    }

    #[cfg(all(feature = "qwen-row-stage", not(feature = "qwen-row-up")))]
    pub(super) fn down_reuse(self, x: &[f32], y: &mut [f32], fed: bool) -> Result<(), u32> {
        extern "C" {
            fn hal_q_stage_down(x: *const f32, n: u32);
        }
        let n = x.len() / F;
        assert!(n == 1 || n == 2);
        assert_eq!((self.rows, self.cols, self.panel), (D, F, 768));
        assert_eq!((x.len(), y.len()), (n * F, n * D));
        #[cfg(feature = "qwen-solo")]
        if n == 1 {
            return self.solo_down::<false>(x, y);
        }
        #[cfg(any(feature = "qwen-chain-down", feature = "qwen-prefix"))]
        if n == 2 {
            return self.chain_down::<false>(x, y, fed);
        }
        #[cfg(feature = "qwen-row-spill")]
        if n == 2 {
            return self.spilled_down(x, y);
        }
        self.rows(768, D - 768)
            .gpu(x, n, &mut y[768..], D, fed, || unsafe {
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
        #[cfg(feature = "qwen-phases")]
        let start = super::stamp();
        #[cfg(feature = "qwen-widths")]
        unsafe {
            super::hal_q_count_start()
        };
        let err = unsafe { hal_q_cross(g.codes.as_ptr(), u.codes.as_ptr(), x.as_ptr(), n as u32) };
        #[cfg(feature = "qwen-phases")]
        let waited = super::stamp();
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
        #[cfg(feature = "qwen-phases")]
        {
            extern "C" {
                fn hal_q_cross_stamps(out: *mut u32);
            }
            let end = super::stamp();
            let mut t = [0; 2];
            unsafe { hal_q_cross_stamps(t.as_mut_ptr()) };
            super::phases::job(n, 0, [start, t[0], t[1], waited, end]);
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

    // Keep the three wide panels intact. The ARM consumes a completed
    // panel while the QPUs write to the other half of their own scratch.
    // Each bank is returned only after wait + output invalidation.
    #[cfg(feature = "qwen-peel")]
    fn partial_gate(self, up: Self, x: &[f32], gate: &mut [f32], out: &[f32]) -> Result<(), u32> {
        const FIRST: usize = if cfg!(feature = "qwen-peel-long") {
            3072
        } else {
            1536
        };
        const REST: usize = MAIN - FIRST;
        const COPY: bool = cfg!(feature = "qwen-peel-copy");
        let n = x.len() / D;
        assert!((1..=2).contains(&n) && gate.len() == n * F && out.len() == n * F);
        assert_eq!((self.pitch, up.pitch), (1536, 1536));
        let mut a = core::ptr::null();
        let mut b = core::ptr::null();
        self.rows(0, FIRST).gpu_op::<false, false>(
            x,
            n,
            gate,
            F,
            true,
            Some((1, &mut a)),
            |g| finish(g, out, MAIN, END),
        )?;
        crate::service();
        if usb::cancelled() {
            return Ok(());
        }
        let mut valid = true;
        self.rows(FIRST, REST).gpu_op::<false, false>(
            x,
            n,
            gate,
            F,
            true,
            Some((2, &mut b)),
            |g| {
                // SAFETY: only bank 2 is in flight. The slice ends before
                // bank 1 can be reused for up (bank 0 in the HAL).
                let done = unsafe { core::slice::from_raw_parts(a, n * FIRST) };
                for (src, dst) in done.chunks_exact(FIRST).zip(g.chunks_exact_mut(F)) {
                    let dst = &mut dst[..FIRST];
                    valid &= if COPY {
                        copy_checked(src, dst)
                    } else {
                        crate::net::activate_from(src, dst)
                    };
                    crate::service();
                }
            },
        )?;
        if !valid {
            return Err(14);
        }
        crate::service();
        if usb::cancelled() {
            return Ok(());
        }
        #[cfg(feature = "qwen-cascade")]
        {
            const _: () = assert!(FIRST == 1536 && REST == 3072 && !COPY);
            // Bank 2 will be reused before cascade_up returns.
            return up.cascade_up(x, gate, b);
        }
        #[cfg(not(feature = "qwen-cascade"))]
        {
            // SAFETY: bank 2 is complete. The subsequent up output starts
            // at zero and occupies at most 2 * 4608 floats, all in bank 1.
            let done = unsafe { core::slice::from_raw_parts(b, n * REST) };
            if COPY {
                for (src, dst) in done.chunks_exact(REST).zip(gate.chunks_exact_mut(F)) {
                    if !copy_checked(src, &mut dst[FIRST..MAIN]) {
                        return Err(14);
                    }
                }
            }
            up.rows(0, MAIN)
                .gpu_op::<true, { !COPY }>(x, n, gate, F, true, None, |g| {
                    if !COPY {
                        for (src, dst) in done.chunks_exact(REST).zip(g.chunks_exact_mut(F)) {
                            let dst = &mut dst[FIRST..MAIN];
                            if !crate::net::activate_from(src, dst) {
                                valid = false;
                                dst.fill(0.);
                            }
                            crate::service();
                        }
                    }
                })?;
            if valid {
                Ok(())
            } else {
                Err(14)
            }
        }
    }

    // The first gate panel is activated already. The other two are in
    // bank 2. Only consume a bank after wait and invalidation, never while
    // the QPUs are writing to it. No bank is returned to the caller.
    #[cfg(feature = "qwen-cascade")]
    fn cascade_up(self, x: &[f32], gate: &mut [f32], second_gate: *const f32) -> Result<(), u32> {
        const STEP: usize = 1536;
        const LEAD: usize = MAIN - STEP;
        let n = x.len() / D;
        assert_eq!(gate.len(), n * F);
        let mut first = core::ptr::null();
        let mut last = core::ptr::null();
        let mut valid = true;
        self.rows(0, LEAD).gpu_op::<false, false>(
            x,
            n,
            gate,
            F,
            true,
            Some((1, &mut first)),
            |g| {
                // SAFETY: bank 2 belongs to the CPU only until this
                // callback returns. The next submit will overwrite it.
                let second_gate = unsafe { core::slice::from_raw_parts(second_gate, n * LEAD) };
                for (src, dst) in second_gate.chunks_exact(LEAD).zip(g.chunks_exact_mut(F)) {
                    valid &= crate::net::activate_from(src, &mut dst[STEP..MAIN]);
                    crate::service();
                }
            },
        )?;
        if !valid {
            return Err(14);
        }
        crate::service();
        if usb::cancelled() {
            return Ok(());
        }
        fn finish_up(
            g: &mut [f32],
            values: &[f32],
            start: usize,
            count: usize,
            last: bool,
        ) -> Result<(), u32> {
            extern "C" {
                fn qw_mul_checked(src: *const f32, dst: *mut f32, n: usize) -> usize;
                #[cfg(all(
                    feature = "qwen-feed",
                    not(any(feature = "qwen-panel-reg", feature = "qwen-panel-256"))
                ))]
                fn hal_q_cascade_stage(gate: *const f32, last: u32) -> u32;
            }
            // Each call consumes full rows of 1536 or 3072 words.
            assert_eq!(values.len(), g.len() / F * count);
            #[cfg(any(feature = "qwen-panel-reg", feature = "qwen-panel-256"))]
            if g.len() == 2 * F {
                extern "C" {
                    fn hal_q_cascade_panel(gate: *mut f32, up: *const f32, last: u32) -> u32;
                }
                assert_eq!((start, count), if last { (3072, 1536) } else { (0, 3072) });
                // SAFETY: each span contains two complete rows. The HAL
                // verifies the up result bank before writing either gate row.
                let e =
                    unsafe { hal_q_cascade_panel(g.as_mut_ptr(), values.as_ptr(), last as u32) };
                return if e == 0 { Ok(()) } else { Err(e) };
            }
            for (src, dst) in values.chunks_exact(count).zip(g.chunks_exact_mut(F)) {
                let out = &mut dst[start..start + count];
                if unsafe { qw_mul_checked(src.as_ptr(), out.as_mut_ptr(), count) } != 0 {
                    return Err(14);
                }
            }
            #[cfg(all(
                feature = "qwen-feed",
                not(any(feature = "qwen-panel-reg", feature = "qwen-panel-256"))
            ))]
            if g.len() == 2 * F {
                // The previous tail has already been multiplied. Publish
                // the tag only after all three up panels have passed.
                let e = unsafe { hal_q_cascade_stage(g.as_ptr(), last as u32) };
                if e != 0 {
                    return Err(e);
                }
            }
            #[cfg(not(feature = "qwen-feed"))]
            let _ = last;
            Ok(())
        }
        let mut result = Ok(());
        self.rows(LEAD, STEP).gpu_op::<false, false>(
            x,
            n,
            gate,
            F,
            true,
            Some((2, &mut last)),
            |g| {
                // SAFETY: bank 1 is complete and disjoint from bank 2.
                let src = unsafe { core::slice::from_raw_parts(first, n * LEAD) };
                result = finish_up(g, src, 0, LEAD, false);
            },
        )?;
        result?;
        crate::service();
        if usb::cancelled() {
            return Ok(());
        }
        // SAFETY: the final up panel has completed and is now CPU-owned.
        let src = unsafe { core::slice::from_raw_parts(last, n * STEP) };
        finish_up(gate, src, LEAD, STEP, true)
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
        #[cfg(feature = "qwen-chain-gate")]
        if x.len() == 2 * D {
            return self.chain_gate(up, x, gate, out);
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
        #[cfg(feature = "qwen-peel")]
        if matches!(x.len() / D, 1 | 2) {
            return self.partial_gate(up, x, gate, out);
        }
        #[cfg(all(feature = "qwen-stage-ff", not(feature = "qwen-paired-ff")))]
        if (!cfg!(feature = "qwen-receive-single") && !cfg!(feature = "qwen-receive-pair"))
            || (cfg!(feature = "qwen-receive-single") && x.len() == D)
            || (cfg!(feature = "qwen-receive-pair") && x.len() == 2 * D)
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
            return if valid { Ok(()) } else { Err(14) };
        }
        #[cfg(not(all(feature = "qwen-cross", feature = "qwen-paired-ff")))]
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
                        #[cfg(feature = "qwen-bus")]
                        super::bus::inject(n);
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

// Startup tests and ordinary projections always overwrite their scratch.
// Only a forward pass that owns the residual can request addition.
#[cfg(any(
    feature = "qwen-solo",
    feature = "qwen-prefix",
    feature = "qwen-chain-down"
))]
#[inline]
fn receive<const ADD: bool>(src: &[f32], dst: &mut [f32]) -> bool {
    #[cfg(feature = "qwen-add-down")]
    if ADD {
        return super::residual::add_checked(src, dst);
    }
    copy_checked(src, dst)
}

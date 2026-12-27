    // CPU replay candidate. HAL bank 2 retains the first up tile until
    // its product is checked. The second tile writes to bank 1.
    #[cfg(feature = "qwen-peel")]
    fn partial_gate(self, up: Self, x: &[f32], gate: &mut [f32], out: &[f32]) -> Result<(), u32> {
        const FIRST: usize = 3072;
        let n = x.len() / D;
        let ready = if n == 2 { 3264 } else { FIRST };
        assert!((1..=2).contains(&n) && gate.len() == n * F && out.len() == n * F);
        self.rows(0, MAIN).gpu_op::<false, false>(
            x, n, gate, F, true, None, |g| finish(g, out, MAIN, END),
        )?;
        crate::service();
        if usb::cancelled() {
            return Ok(());
        }
        let mut bank = core::ptr::null();
        up.rows(0, FIRST).gpu_op::<false, false>(
            x, n, gate, F, true, Some((2, &mut bank)), |g| {
                for row in g.chunks_exact_mut(F) {
                    crate::net::activate_slice(&mut row[..ready]);
                    crate::service();
                }
            },
        )?;
        crate::service();
        if usb::cancelled() {
            return Ok(());
        }
        // The second projection's destination starts at FIRST. Split
        // outputs across the positions explicitly to avoid aliasing
        // the prefix with the callback.
        let mut other = core::ptr::null();
        let mut valid = true;
        extern "C" {
            fn qw_mul_checked(src: *const f32, dst: *mut f32, n: usize) -> usize;
        }
        up.rows(FIRST, MAIN-FIRST).gpu_op::<false, false>(
            x, n, gate, F, true, Some((1, &mut other)), |g| {
                // SAFETY: bank 2 completed, only bank 1 is in flight.
                let vals = unsafe { core::slice::from_raw_parts(bank, n*FIRST) };
                for (src, dst) in vals.chunks_exact(FIRST).zip(g.chunks_exact_mut(F)) {
                    valid &= unsafe { qw_mul_checked(src.as_ptr(), dst.as_mut_ptr(), FIRST) } == 0;
                    crate::net::activate_slice(&mut dst[ready..MAIN]);
                    crate::service();
                }
            },
        )?;
        // SAFETY: both banks completed and no other job starts here.
        let vals = unsafe { core::slice::from_raw_parts(other, n*(MAIN-FIRST)) };
        for (src, dst) in vals.chunks_exact(MAIN-FIRST).zip(gate.chunks_exact_mut(F)) {
            valid &= unsafe { qw_mul_checked(src.as_ptr(), dst[FIRST..MAIN].as_mut_ptr(), MAIN-FIRST) } == 0;
        }
        if valid { Ok(()) } else { Err(14) }
    }

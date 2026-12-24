//! ARM1176JZF-S only. The two adjacent query heads share the same K,V.
//! start.S enables scalar VFPv2 with IRQ/FIQ masked. No compiler code
//! or callbacks may execute until the asm has restored FPSCR. The Mac
//! implementation checks the same packing, indexing and tail handling.
use super::*;

type Panel = [[f32; 8]; HEAD];
type Tile = [Vector; 4];
const _: () = assert!(D == 1280 && HEAD == 80 && CTX == 2048 && PAIR == 160);

impl<const C: usize> Products<C> {
    #[inline(always)]
    fn four(&self, packed: u32) -> [f32; 4] {
        #[cfg(target_arch = "arm")]
        {
            const {
                assert!(C == 128 || C == 256);
            }
            let (a, b, c, d): (u32, u32, u32, u32);
            // SAFETY: address offsets are multiples of 4 below C * 4. Read
            // four entries before consuming any, so register dependencies
            // do not immediately follow an LDR. No FP or flag changes.
            unsafe {
                core::arch::asm!(
                    "mov {tmp}, #{mask4}",
                    "and {a}, {q}, #{mask}",
                    "and {b}, {tmp}, {q}, lsr #{bshift}",
                    "and {c}, {tmp}, {q}, lsr #{cshift}",
                    "and {d}, {tmp}, {q}, lsr #{dshift}",
                    "ldr {a}, [{base}, {a}, lsl #2]",
                    "ldr {b}, [{base}, {b}]",
                    "ldr {c}, [{base}, {c}]",
                    "ldr {d}, [{base}, {d}]",
                    "and {tmp}, {bias}, {a}, asr #31",
                    "add {a}, {tmp}, {a}, ror #1",
                    "and {tmp}, {bias}, {b}, asr #31",
                    "add {b}, {tmp}, {b}, ror #1",
                    "and {tmp}, {bias}, {c}, asr #31",
                    "add {c}, {tmp}, {c}, ror #1",
                    "and {tmp}, {bias}, {d}, asr #31",
                    "add {d}, {tmp}, {d}, ror #1",
                    a=out(reg) a, b=out(reg) b, c=out(reg) c,d=out(reg) d,tmp=out(reg) _,
                    q=in(reg) packed, base=in(reg) self.row.as_ptr(), bias=in(reg) self.bias,
                    mask=const C-1, mask4=const (C-1)*4,
                    bshift=const C.trailing_zeros()-2,
                    cshift=const C.trailing_zeros()*2-2,
                    dshift=const C.trailing_zeros()*3-2,
                    options(pure, readonly, nostack, preserves_flags),
                );
            }
            [a, b, c, d].map(f32::from_bits)
        }
        #[cfg(not(target_arch = "arm"))]
        core::array::from_fn(|i| {
            self.value((packed >> (i as u32 * C.trailing_zeros())) as usize & (C - 1))
        })
    }

    #[inline(always)]
    fn emit(&self, word: u32, at: usize, emit: &mut impl FnMut(usize, f32)) {
        for (i, x) in self.four(word).into_iter().enumerate() {
            emit(at + i, x)
        }
    }
}

#[inline(always)]
pub(super) fn keys(src: &[u8; KEY], mut emit: impl FnMut(usize, f32)) {
    let scale = f32::from_le_bytes(src[..4].try_into().unwrap());
    let Some(lut) = Products::for_scale(&K_PRODUCTS, scale) else {
        return unusual(src, 8, &mut emit);
    };
    // SAFETY: every bit pattern is a valid u32. Use only a completely
    // aligned payload, otherwise continue with the byte fallback.
    if let ([], words, []) = unsafe { src[4..].align_to::<u32>() } {
        for (j, &w) in words.iter().enumerate() {
            lut.emit(u32::from_le(w), j * 4, &mut emit);
        }
        return;
    }
    super::keys(src, emit);
}

#[inline(always)]
pub(super) fn values(src: &[u8; VALUE], mut emit: impl FnMut(usize, f32)) {
    // A V row is 74 bytes. Every other scale is only two-byte aligned.
    let scale = f32::from_le_bytes(src[..4].try_into().unwrap());
    let Some(lut) = Products::for_scale(&V_PRODUCTS, scale) else {
        return unusual(src, 7, &mut emit);
    };

    // SAFETY: all u16 are valid, with at most two-byte alignment. Seven
    // halfwords contain exactly sixteen codes. No final-row padding needed.
    if let ([], words, []) = unsafe { src[4..].align_to::<u16>() } {
        for (j, p) in words.as_chunks::<7>().0.iter().enumerate() {
            let [a, b, c, d, e, f, g] = p.map(|x| u32::from(u16::from_le(x)));
            let i = j * 16;
            lut.emit(a | (b << 16), i, &mut emit);
            lut.emit((b >> 12) | (c << 4) | (d << 20), i + 4, &mut emit);
            lut.emit((d >> 8) | (e << 8) | (f << 24), i + 8, &mut emit);
            lut.emit((f >> 4) | (g << 12), i + 12, &mut emit);
        }
        return;
    }
    super::values(src, emit);
}

// Each column has a contiguous group of eight keys in time order.
// Two heads sharing a key. Each lane accumulates one time position.
#[cfg(target_arch = "arm")]
#[inline(never)]
fn dual(panel: &Panel, pair: &[f32; PAIR]) -> [[f32; 8]; 2] {
    let mut output = [[0f32; 8]; 2];
    // SAFETY: the two queries are 80 words apart. For every column,
    // s8..s15 supply the same eight keys to both accumulators. The
    // panel and result contain exactly 80*8 and 2*8 floats. LEN and
    // STRIDE are zero on entry. Restore FPSCR before leaving the asm.
    unsafe {
        core::arch::asm!(
            "vmrs {save},fpscr",
            "orr {tmp},{save},#0x70000",
            "vmsr fpscr,{tmp}",
            "vldmia {dest},{{s16-s31}}",
            "2:",
            "vldr s0,[{left}]",
            "vldr s1,[{left},#320]",
            "add {left},{left},#4",
            "vldmia {panel}!,{{s8-s15}}",
            "vmla.f32 s16,s8,s0",
            "vmla.f32 s24,s8,s1",
            "subs {n},{n},#1",
            "bne 2b",
            "vmul.f32 s16,s16,s2",
            "vmul.f32 s24,s24,s2",
            "vstmia {dest},{{s16-s31}}",
            "vmsr fpscr,{save}",
            save=out(reg) _, tmp=out(reg) _,left=inout(reg) pair.as_ptr()=>_,
            panel=inout(reg) panel.as_ptr()=>_,dest=in(reg) output.as_mut_ptr(),
            n=inout(reg) HEAD=>_,in("s2") 0.1118034_f32,out("d0") _,
            out("d4") _,out("d5") _,out("d6") _,out("d7") _,
            out("d8") _,out("d9") _,out("d10") _,out("d11") _,
            out("d12") _,out("d13") _,out("d14") _,out("d15") _,
            options(nostack)
        );
    }
    output
}

#[cfg(not(target_arch = "arm"))]
fn dual(panel: &Panel, pair: &[f32; PAIR]) -> [[f32; 8]; 2] {
    core::array::from_fn(|h| {
        core::array::from_fn(|i| {
            (0..HEAD).fold(0., |a, j| mac(a, pair[h * HEAD + j], panel[j][i])) * 0.1118034
        })
    })
}

#[inline(never)]
pub(super) fn score(used: usize, col: usize, q: &[f32], live: &[[u8; KEY]], scores: &mut [Scores]) {
    let mut panel = [[0.; 8]; HEAD];
    let mut t = 0;
    // Positions through 'used' are visible to every query in the call.
    for chunk in live[..=used].chunks_exact(8) {
        for (lane, key) in chunk.iter().enumerate() {
            keys(key, |j, x| panel[j][lane] = x);
        }
        for (i, heads) in scores.iter_mut().enumerate() {
            let at = i * D + col;
            let result = dual(&panel, q[at..at + PAIR].try_into().unwrap());
            for h in 0..2 {
                heads[h][t..t + 8].copy_from_slice(&result[h]);
            }
        }
        t += 8;
    }
    // The last partial group and the causal triangle use the scalar path.
    let mut row = [0.; HEAD];
    for (i, key) in live.iter().enumerate().skip(t) {
        keys(key, |j, x| row[j] = x);
        score_batch(i, col, i.saturating_sub(used), q, &row, scores);
    }
}

#[cfg(target_arch = "arm")]
#[inline(never)]
fn add_tile(t: usize, col: usize, out: &mut [f32], rows: &Tile, scores: &[Scores]) {
    assert!(t <= CTX - 4 && col + PAIR <= D && !scores.is_empty() && out.len() == scores.len() * D);
    // SAFETY: within a query read four live probabilities per head 8192
    // bytes apart. Both 80-column outputs use 10 groups of eight floats.
    // The value cursor advances 3x320 then returns by 928 for each group,
    // a net 32 bytes. It returns to row zero after 10 groups. No Rust
    // executes until FPSCR is restored. start.S sets STRIDE=0, LEN=0.
    unsafe {
        core::arch::asm!(
            "vmrs {saved},fpscr",
            "orr {j},{saved},#0x70000",
            "vmsr fpscr,{j}",
            "2:",
            "vldmia {w},{{s0-s3}}",
            "add {w},{w},#8192",
            "vldmia {w},{{s4-s7}}",
            "add {w},{w},#8192",
            "add {b},{a},#320",
            "mov {j},#10",
            "3:",
            "vldmia {a},{{s16-s23}}",
            "vldmia {b},{{s24-s31}}",
            "vldmia {v},{{s8-s15}}",
            "add {v},{v},#320",
            "vmla.f32 s16,s8,s0",
            "vmla.f32 s24,s8,s4",
            "vldmia {v},{{s8-s15}}",
            "add {v},{v},#320",
            "vmla.f32 s16,s8,s1",
            "vmla.f32 s24,s8,s5",
            "vldmia {v},{{s8-s15}}",
            "add {v},{v},#320",
            "vmla.f32 s16,s8,s2",
            "vmla.f32 s24,s8,s6",
            "vldmia {v},{{s8-s15}}",
            "sub {v},{v},#928",
            "vmla.f32 s16,s8,s3",
            "vmla.f32 s24,s8,s7",
            "vstmia {a}!,{{s16-s23}}",
            "vstmia {b}!,{{s24-s31}}",
            "subs {j},{j},#1",
            "bne 3b",
            "sub {v},{v},#320",
            "add {a},{a},#4800",
            "subs {n},{n},#1",
            "bne 2b",
            "vmsr fpscr,{saved}",
            saved=out(reg) _, j=out(reg) _, b=out(reg) _,
            a=inout(reg) out.as_mut_ptr().add(col)=>_,
            n=inout(reg) scores.len()=>_,
            w=inout(reg) scores.as_ptr().cast::<f32>().add(t)=>_,
            v=inout(reg) rows.as_ptr()=>_,
            out("d0") _,out("d1") _,out("d2") _,out("d3") _,
            out("d4") _,out("d5") _,out("d6") _,out("d7") _,
            out("d8") _,out("d9") _,out("d10") _,out("d11") _,
            out("d12") _,out("d13") _,out("d14") _,out("d15") _,
            options(nostack),
        );
    }
}

#[cfg(not(target_arch = "arm"))]
fn add_tile(t: usize, col: usize, out: &mut [f32], rows: &Tile, scores: &[Scores]) {
    for (j, row) in rows.iter().enumerate() {
        value_batch(t + j, col, 0, out, row, scores);
    }
}

#[inline(never)]
pub(super) fn weighted(
    used: usize,
    col: usize,
    out: &mut [f32],
    live: &[[u8; VALUE]],
    scores: &[Scores],
) {
    let mut rows = [[0.; HEAD]; 4];
    let mut t = 0;
    for block in live[..=used].chunks_exact(4) {
        for (row, src) in rows.iter_mut().zip(block) {
            values(src, |j, x| row[j] = x);
        }
        add_tile(t, col, out, &rows, scores);
        t += 4;
    }
    for (i, src) in live.iter().enumerate().skip(t) {
        values(src, |j, x| rows[0][j] = x);
        value_batch(i, col, i.saturating_sub(used), out, &rows[0], scores);
    }
}

//! ARM1176JZF-S only. The two adjacent query heads share the same K,V.
//! start.S enables scalar VFPv2 with IRQ/FIQ masked. No compiler code
//! or callbacks may execute until the asm has restored FPSCR. The Mac
//! implementation checks the same packing, indexing and tail handling.
use super::*;

type Panel = [[f32; 8]; HEAD];
const ROWS: usize = 16;
type Tile = [Vector; ROWS];
const _: () = assert!(D == 1280 && HEAD == 80 && CTX == 2048 && PAIR == 160);

// One 1 KiB table for both offset-binary formats. Keep the original
// FP32 multiply by the scale stored in each row.
static SIGNED: [f32; 256] = {
    let mut table = [0.; 256];
    let mut i = 0;
    while i < 256 {
        table[i] = (i as i32 - 127) as f32;
        i += 1;
    }
    table
};

#[inline(always)]
pub(super) fn keys(src: &[u8; KEY], mut emit: impl FnMut(usize, f32)) {
    let scale = f32::from_le_bytes(src[..4].try_into().unwrap());
    for (g, p) in src[4..].as_chunks::<16>().0.iter().enumerate() {
        let integers = p.map(|x| SIGNED[x as usize]);
        let scaled = integers.map(|x| x * scale);
        for j in 0..16 {
            emit(16 * g + j, scaled[j]);
        }
    }
}

#[inline(always)]
pub(super) fn values(src: &[u8; VALUE], out: &mut Vector) {
    let scale = f32::from_le_bytes(src[..4].try_into().unwrap());
    // SAFETY: every bit pattern is a valid u16. Handle an odd address
    // without assuming the device cache is aligned. Seven little-endian
    // halfwords contain exactly four groups of four 7-bit codes.
    if let ([], words, []) = unsafe { src[4..].align_to::<u16>() } {
        for (p, q) in words
            .as_chunks::<7>()
            .0
            .iter()
            .zip(out.as_chunks_mut::<16>().0)
        {
            let [a, b, c, d, e, f, g] = p.map(|v| u32::from(u16::from_le(v)));
            let values = [
                a | (b << 16),
                (b >> 12) | (c << 4) | (d << 20),
                (d >> 8) | (e << 8) | (f << 24),
                (f >> 4) | (g << 12),
            ];
            for (word, slot) in values.into_iter().zip(q.as_chunks_mut::<4>().0) {
                for i in 0..4 {
                    slot[i] = SIGNED[64 + ((word >> (7 * i)) & 127) as usize] * scale;
                }
            }
        }
    } else {
        get(src, 7, out);
    }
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
    assert!(
        t <= CTX - ROWS && col + PAIR <= D && !scores.is_empty() && out.len() == scores.len() * D
    );
    // SAFETY: t..t+ROWS is live for both heads. Their score arrays are
    // 8192 bytes apart. Each group of four rows advances w by 16 B and
    // v by 4*320 B. Rewind both, then advance v by eight columns. After
    // ten column groups, advance w and both outputs to the next query.
    // No Rust or callbacks run with the non-default FPSCR.
    unsafe {
        core::arch::asm!(
            "vmrs {saved},fpscr",
            "orr {j},{saved},#0x70000",
            "vmsr fpscr,{j}",
            "2:",
            "add {b},{a},#320",
            "mov {j},#10",
            "3:",
            "vldmia {a},{{s16-s23}}",
            "vldmia {b},{{s24-s31}}",
            ".rept {groups}",
            "add {c},{w},#8192",
            "vldmia {w}!,{{s0-s3}}",
            "vldmia {c},{{s4-s7}}",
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
            "add {v},{v},#320",
            "vmla.f32 s16,s8,s3",
            "vmla.f32 s24,s8,s7",
            ".endr",
            "sub {v},{v},#{bytes}",
            "add {v},{v},#32",
            "sub {w},{w},#{weights}",
            "vstmia {a}!,{{s16-s23}}",
            "vstmia {b}!,{{s24-s31}}",
            "subs {j},{j},#1",
            "bne 3b",
            "sub {v},{v},#320",
            "add {w},{w},#16384",
            "add {a},{a},#4800",
            "subs {n},{n},#1",
            "bne 2b",
            "vmsr fpscr,{saved}",
            groups=const ROWS/4, bytes=const ROWS*HEAD*4, weights=const ROWS*4,
            saved=out(reg) _, j=out(reg) _, b=out(reg) _, c=out(reg) _,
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
    let mut rows = [[0.; HEAD]; ROWS];
    let mut t = 0;
    for block in live[..=used].chunks_exact(ROWS) {
        for (row, src) in rows.iter_mut().zip(block) {
            values(src, row);
        }
        add_tile(t, col, out, &rows, scores);
        t += ROWS;
    }
    for (i, src) in live.iter().enumerate().skip(t) {
        values(src, &mut rows[0]);
        value_batch(i, col, i.saturating_sub(used), out, &rows[0], scores);
    }
}

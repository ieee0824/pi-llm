//! Explicit registers and memory broadcasts for the opt-in VNNI kernels.
//! The only varying dimensions are fixed here. No executable input at runtime.
use std::fmt::Write;

#[derive(Clone, Copy, PartialEq)]
enum Layout {
    Word,
    Byte,
    Swap,
    Vbmi,
    Leading,
    Next,
}

fn kernel(dst: &mut String, rows: usize, n: usize, layout: Layout, prefetch: bool) {
    let byte = layout == Layout::Byte;
    let leading = layout == Layout::Leading;
    let next = layout == Layout::Next;
    let swap = layout == Layout::Swap || (next && n == 1);
    let vbmi = layout == Layout::Vbmi || leading || (next && n == 2);
    assert!(!leading || n == 2);
    assert!(!next || (1..=2).contains(&n));
    let chains = if vbmi { 2 } else { 4 };
    // Avoid x64 ABI saves of XMM6-7 on the common two-input path.
    let base = if vbmi && n == 2 { 2 } else { 4 };
    assert!(!(swap || vbmi) || rows == 16 && prefetch);
    assert!(!vbmi || n >= 2);
    let v = if rows == 16 { "zmm" } else { "ymm" };
    let prefix = if rows == 16 { "z" } else { "y" };
    let how = match layout {
        Layout::Word => "word",
        Layout::Byte => "byte",
        Layout::Swap => "swap",
        Layout::Vbmi => "vbmi",
        Layout::Leading => "leading",
        Layout::Next => "next",
    };
    let pf = if prefetch { "pf" } else { "" };
    let mut body = String::new();
    let mut e = |s: String| writeln!(body, "    {s}").unwrap();
    let bcast = |p: usize, index: usize| {
        // asm! requires escaped braces around the EVEX broadcast qualifier.
        format!("dword ptr [{{x{p}}} + {}]{{{{1to{rows}}}}}", 4 * index)
    };
    let bytes = rows * 4;
    for p in 0..n {
        e(format!("vpxord {v}{p}, {v}{p}, {v}{p}"));
    }
    // 0..n: running FP32 totals. Up to 16 integer chains follow.
    // 20..22: masks. 23..27: four code vectors and scales.
    for j in 0..if byte || vbmi {
        1
    } else if swap {
        2
    } else {
        3
    } {
        let index = if byte { 3 } else { j };
        e(format!(
            "vpbroadcastd {v}{}, dword ptr [{{masks}}+{}]",
            20 + j,
            4 * index
        ));
    }
    if vbmi {
        for (i, reg) in [21, 22, 31].into_iter().enumerate() {
            e(format!(
                "vpbroadcastq zmm{reg}, qword ptr [{{masks}} + {}]",
                32 + i * 8
            ));
        }
    } else if swap {
        // The last four dwords are the same 16-byte permutation in
        // each lane. Load it once per panel, outside the group loop.
        e("vbroadcasti32x4 zmm22, xmmword ptr [{masks} + 16]".into());
    }
    if leading {
        e("vbroadcasti32x4 zmm18, xmmword ptr [{masks} + 56]".into());
    }
    e(".p2align 5".into());
    e("2:".into());
    if prefetch {
        // Clamp to the current group rather than targeting past the last
        // matrix. No out-of-range address is ever issued to a prefetch.
        e(format!("lea {{pf}}, [{{w}} + {}]", 15 * bytes));
        // Next is used only if a whole next panel (>=3 groups)
        // is also in this worker's current chunk.
        if !next {
            e("cmp {count}, 4".into());
            e("cmovb {pf}, {w}".into());
        }
        for offset in [0, 2 * bytes, 4 * bytes] {
            e(format!("prefetcht0 [{{pf}} + {offset}]"));
        }
    }
    for block in 0..5 {
        e(format!(
            "vmovups {v}{}, {v}word ptr [{{w}} + {}]",
            23 + block,
            bytes * block
        ));
    }
    if leading {
        // VPERMD looks at the low four bits of each dword. Move
        // the second weight word there for the odd activation.
        e("vpshufb zmm19, zmm23, zmm18".into());
        for i in 0..4 {
            let index = if i % 2 == 0 { 23 } else { 19 };
            e(format!(
                "vpermd zmm{}, zmm{index}, zmmword ptr [{{lut}} + {}]",
                base + i,
                64 * i
            ));
        }
        e("add {lut}, 256".into());
    } else {
        for i in base..base + chains * n {
            e(format!("vpxord {v}{i}, {v}{i}, {v}{i}"));
        }
    }
    for block in 0..4 {
        let w = block + 23;
        if byte {
            e(format!("vpandd {v}28, {v}{w}, {v}20"));
            e(format!("vpsrlw {v}29, {v}{w}, 4"));
            e(format!("vpandd {v}29, {v}29, {v}20"));
            // Both q and its unsigned representation are in 0..15.
            // lo is unsigned, hi is signed, so the operand order differs.
            for j in 0..2 {
                let idx = block * 4 + j * 2;
                let q = 28 + j;
                for p in 0..n {
                    let acc = 4 + 4 * p + 2 * j;
                    e(format!(
                        "vpbroadcastd {v}30, dword ptr [{{x{p}}} + {}]",
                        idx * 4
                    ));
                    e(format!(
                        "vpdpbusd {v}{}, {v}{q}, {}",
                        acc + 1,
                        bcast(p, idx + 1)
                    ));
                    e(format!("vpdpbusd {v}{acc}, {v}30, {v}{q}"));
                }
            }
        } else {
            if vbmi {
                // Each control extracts a byte starting at bit 4, 8 or 12
                // of each word. The mask discards all cross-word bits.
                for (reg, control) in [(28, 21), (29, 22), (30, 31)] {
                    e(format!("vpmultishiftqb zmm{reg}, zmm{control}, zmm{w}"));
                }
                for reg in [w, 28, 29, 30] {
                    if leading && block == 0 && reg == w {
                        continue;
                    }
                    e(format!("vpandd zmm{reg}, zmm{reg}, zmm20"));
                }
            } else if swap {
                // [a + 16*b, c + 16*d] -> a, 16*b, c, 16*d as
                // nonnegative i16s. Each byte stays within its own word.
                e(format!("vpshufb zmm31, zmm{w}, zmm22"));
                e(format!("vpandd zmm28, zmm{w}, zmm20"));
                e(format!("vpandd zmm29, zmm{w}, zmm21"));
                e("vpandd zmm30, zmm31, zmm20".into());
                e("vpandd zmm31, zmm31, zmm21".into());
            } else {
                // The top nibble must be shifted before signed multiplication.
                // The other three keep their place values until final reduction.
                for j in 0..3 {
                    e(format!("vpandd {v}{}, {v}{w}, {v}{}", 28 + j, 20 + j));
                }
                e(format!("vpsrlw {v}31, {v}{w}, 12"));
            }
            for j in 0..4 {
                if leading && block == 0 && j == 0 {
                    continue;
                }
                for p in 0..n {
                    e(format!(
                        "vpdpwssd {v}{}, {v}{}, {}",
                        base + chains * p + j % chains,
                        if vbmi { [w, 28, 29, 30][j] } else { 28 + j },
                        bcast(p, 4 * block + j)
                    ));
                }
            }
        }
    }
    for p in 0..n {
        let a = base + chains * p;
        let b = a + 1;
        let c = a + 2;
        let d = a + 3;
        if vbmi {
            // Two chains of 16 products, all four nibbles at unit
            // scale. The complete dot fits in i32 (32 * 15 * 32768).
        } else if swap {
            // At most 16 * 15 * 16 * 32768 = 125829120 in magnitude.
            // Both addends of b are exact multiples of 16, even if negative.
            e(format!("vpaddd zmm{b}, zmm{b}, zmm{d}"));
            e(format!("vpaddd zmm{a}, zmm{a}, zmm{c}"));
            e(format!("vpsrad zmm{b}, zmm{b}, 4"));
        } else if byte {
            e(format!("vpaddd {v}{b}, {v}{b}, {v}{d}"));
            e(format!("vpaddd {v}{a}, {v}{a}, {v}{c}"));
            e(format!("vpslld {v}{b}, {v}{b}, 8"));
        } else {
            // 8 * 15 * 256 * 32768 = 1,006,632,960 < i32::MAX.
            e(format!("vpsrad {v}{b}, {v}{b}, 4"));
            e(format!("vpsrad {v}{c}, {v}{c}, 8"));
            e(format!("vpaddd {v}{a}, {v}{a}, {v}{d}"));
            e(format!("vpaddd {v}{b}, {v}{b}, {v}{c}"));
        }
        e(format!("vpaddd {v}{a}, {v}{a}, {v}{b}"));
        if !leading {
            e(format!("vpsubd {v}{a}, {v}{a}, {}", bcast(p, 16)));
        }
        e(format!("vcvtdq2ps {v}{a}, {v}{a}"));
        e(format!("vmulps {v}{a}, {v}{a}, {}", bcast(p, 17)));
        e(format!("vmulps {v}{a}, {v}{a}, {v}27"));
        e(format!("vaddps {v}{p}, {v}{p}, {v}{a}"));
        e(format!("add {{x{p}}}, 72"));
    }
    e(format!("add {{w}}, {}", bytes * 5));
    e("dec {count}".into());
    e("jnz 2b".into());
    for p in 0..n {
        e(format!(
            "vmovups {v}word ptr [{{out}} + {}], {v}{p}",
            p * bytes
        ));
    }

    let extra = if vbmi { ",avx512vbmi" } else { "" };
    writeln!(
        dst,
        "#[inline(never)] #[target_feature(enable=\"avx512f,avx512bw,avx512vl,avx512vnni{extra}\")]"
    )
    .unwrap();
    let arg = if leading { ", lut: *const u8" } else { "" };
    writeln!(dst,"unsafe fn {prefix}{how}{pf}{n}(w: *const u8, x: *const Input, groups: usize, out: *mut f32{arg}) {{").unwrap();
    writeln!(dst, "unsafe {{ core::arch::asm!(r#\"{body}\"#,").unwrap();
    writeln!(dst,"w=inout(reg) w => _, count=inout(reg) groups => _, out=in(reg) out, masks=in(reg) MASKS.as_ptr(),").unwrap();
    for p in 0..n {
        writeln!(dst, "x{p}=inout(reg) x.add({p}*groups) => _,").unwrap();
    }
    if prefetch {
        writeln!(dst, "pf=out(reg) _,").unwrap();
    }
    if leading {
        writeln!(dst, "lut=inout(reg) lut => _,").unwrap();
    }
    let temps = if leading { 18 } else { 20 };
    for i in (0..n).chain(base..base + chains * n).chain(temps..32) {
        writeln!(dst, "out(\"{v}{i}\") _,").unwrap();
    }
    writeln!(dst, "options(nostack)) }} }}").unwrap();
}

pub fn generate() -> String {
    let mut out = String::new();
    for (rows, prefetch) in [(8, false), (16, false), (16, true)] {
        for layout in [Layout::Word, Layout::Byte] {
            for n in [1, 2, 4] {
                kernel(&mut out, rows, n, layout, prefetch);
            }
        }
    }
    // Optional 16-row verification of the current token and two guesses.
    kernel(&mut out, 16, 3, Layout::Word, true);
    for n in 1..=4 {
        kernel(&mut out, 16, n, Layout::Swap, true);
    }
    for n in 2..=4 {
        kernel(&mut out, 16, n, Layout::Vbmi, true);
    }
    kernel(&mut out, 16, 2, Layout::Leading, true);
    for n in 1..=2 {
        kernel(&mut out, 16, n, Layout::Next, true);
    }
    out
}

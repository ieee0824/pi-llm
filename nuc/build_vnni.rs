//! Explicit registers and memory broadcasts for the opt-in VNNI kernels.
//! The only varying dimensions are fixed here. No executable input at runtime.
use std::fmt::Write;

#[derive(Clone, Copy, PartialEq)]
enum Layout {
    Word,
    Byte,
    Swap,
}

fn kernel(dst: &mut String, rows: usize, n: usize, layout: Layout, prefetch: bool) {
    let byte = layout == Layout::Byte;
    let swap = layout == Layout::Swap;
    assert!(!swap || rows == 16 && prefetch);
    let v = if rows == 16 { "zmm" } else { "ymm" };
    let prefix = if rows == 16 { "z" } else { "y" };
    let how = match layout {
        Layout::Word => "word",
        Layout::Byte => "byte",
        Layout::Swap => "swap",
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
    // 0..3: running FP32 totals. 4..19: four independent integer chains
    // per position. 20..22: masks. 23..27: four code vectors and scales.
    for j in 0..if byte {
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
    if swap {
        // The last four dwords are the same 16-byte permutation in
        // each lane. Load it once per panel, outside the group loop.
        e("vbroadcasti32x4 zmm22, xmmword ptr [{masks} + 16]".into());
    }
    e(".p2align 5".into());
    e("2:".into());
    if prefetch {
        // Clamp to the current group rather than targeting past the last
        // matrix. No out-of-range address is ever issued to a prefetch.
        e(format!("lea {{pf}}, [{{w}} + {}]", 15 * bytes));
        e("cmp {count}, 4".into());
        e("cmovb {pf}, {w}".into());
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
    for i in 4..4 + 4 * n {
        e(format!("vpxord {v}{i}, {v}{i}, {v}{i}"));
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
            if swap {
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
                for p in 0..n {
                    e(format!(
                        "vpdpwssd {v}{}, {v}{}, {}",
                        4 + 4 * p + j,
                        28 + j,
                        bcast(p, 4 * block + j)
                    ));
                }
            }
        }
    }
    for p in 0..n {
        let a = 4 + 4 * p;
        let b = a + 1;
        let c = a + 2;
        let d = a + 3;
        if swap {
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
        e(format!("vpsubd {v}{a}, {v}{a}, {}", bcast(p, 16)));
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

    writeln!(
        dst,
        "#[inline(never)] #[target_feature(enable=\"avx512f,avx512bw,avx512vl,avx512vnni\")]"
    )
    .unwrap();
    writeln!(dst,"unsafe fn {prefix}{how}{pf}{n}(w: *const u8, x: *const Input, groups: usize, out: *mut f32) {{").unwrap();
    writeln!(dst, "unsafe {{ core::arch::asm!(r#\"{body}\"#,").unwrap();
    writeln!(dst,"w=inout(reg) w => _, count=inout(reg) groups => _, out=in(reg) out, masks=in(reg) MASKS.as_ptr(),").unwrap();
    for p in 0..n {
        writeln!(dst, "x{p}=inout(reg) x.add({p}*groups) => _,").unwrap();
    }
    if prefetch {
        writeln!(dst, "pf=out(reg) _,").unwrap();
    }
    for i in (0..n).chain(4..4 + 4 * n).chain(20..32) {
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
    out
}

//! Emit a fixed set of AVX2 kernels at build time. No runtime code generation.
//! The inline asm constrains the register lifetimes that LLVM otherwise
//! extends across an entire group of 16 (32 for N=2) dot products.
use std::fmt::Write;

#[derive(Clone, Copy, PartialEq)]
enum Kind {
    Gpr,
    Direct,
    Pipe,
    Shuffle,
    Fold,
    Expanded,
    Split,
}

use Kind::*;

fn function(dst: &mut String, name: &str, k: Kind, n: usize) {
    // ymm0..7 hold the live FP32 row totals and integer chains. The
    // remaining registers are masks (8..10), two consecutive data blocks
    // (11..12), the active nibble (13), broadcast (14), and dot (15).
    let staged = matches!(k, Pipe | Shuffle | Fold);
    let chains = match k {
        Fold => 3,
        Gpr | Direct => 1,
        _ => 4 / n,
    };
    assert!(n + chains * n <= 8);
    let mut b = String::new();
    let mut emit = |s: String| writeln!(b, "    {s}").unwrap();
    for i in 0..n {
        emit(format!("vxorps xmm{i}, xmm{i}, xmm{i}"));
    }
    if k != Expanded {
        emit("vpcmpeqd ymm8, ymm8, ymm8".into());
        emit("vpsrlw ymm8, ymm8, 12".into());
    }
    if k == Shuffle {
        emit("vbroadcasti128 ymm9, xmmword ptr [{swap}]".into());
    }
    if k == Fold {
        emit("vpsllw ymm9, ymm8, 4".into());
        emit("vpsllw ymm10, ymm8, 8".into());
    }
    emit(".p2align 5".into());
    emit("2:".into());
    let mut live = [false; 8];
    let mut pending = None;
    let block = |i: usize| {
        format!(
            "vmovdqu ymm{}, ymmword ptr [{{w}} + {}]",
            11 + i % 2,
            32 * i
        )
    };
    if staged {
        emit(block(0));
        emit(block(1));
    }
    for i in 0..4 {
        let w = 11 + i % 2;
        if !staged && k != Expanded {
            emit(block(i));
        }
        for j in 0..4 {
            let index = i * 4 + j;
            let chain = if k == Fold {
                [0, 1, 2, 0][j]
            } else {
                index % chains
            };
            if k == Expanded {
                emit(format!(
                    "vpmovsxbw ymm13, xmmword ptr [{{w}} + {}]",
                    16 * index
                ));
            } else if j == 3 {
                emit(format!("vpsrlw ymm13, ymm{w}, 12"));
            } else if k == Fold {
                emit(format!("vpand ymm13, ymm{w}, ymm{}", 8 + j));
            } else if j == 0 {
                emit(format!("vpand ymm13, ymm{w}, ymm8"));
            } else {
                if k == Shuffle && j == 2 {
                    emit(format!("vpshufb ymm13, ymm{w}, ymm9"));
                } else {
                    emit(format!("vpsrlw ymm13, ymm{w}, {}", 4 * j));
                }
                emit("vpand ymm13, ymm13, ymm8".into());
            }
            // The previous data block is now dead. Never read through
            // the end of a panel, even at the end of the last group.
            if staged && j == 3 && i + 2 < 4 {
                emit(block(i + 2));
            }
            for p in 0..n {
                let sum = n + p * chains + chain;
                emit(format!(
                    "vpbroadcastd ymm14, dword ptr [{{x{p}}} + {}]",
                    index * 4
                ));
                if let Some(prev) = pending.take() {
                    emit(format!("vpaddd ymm{prev}, ymm{prev}, ymm15"));
                }
                if !live[sum] {
                    emit(format!("vpmaddwd ymm{sum}, ymm13, ymm14"));
                    live[sum] = true;
                } else {
                    emit("vpmaddwd ymm15, ymm13, ymm14".into());
                    if staged {
                        pending = Some(sum);
                    } else {
                        emit(format!("vpaddd ymm{sum}, ymm{sum}, ymm15"));
                    }
                }
            }
        }
    }
    let scale = if k == Expanded { 256 } else { 128 };
    emit(format!("vmovups ymm11, ymmword ptr [{{w}} + {scale}]"));
    if let Some(prev) = pending {
        emit(format!("vpaddd ymm{prev}, ymm{prev}, ymm15"));
    }
    for p in 0..n {
        let sum = n + p * chains;
        for i in 1..chains {
            let part = sum + i;
            if k == Fold {
                // The partial sum is exactly divisible by 2^(4*i).
                emit(format!("vpsrad ymm{part}, ymm{part}, {}", 4 * i));
            }
            emit(format!("vpaddd ymm{sum}, ymm{sum}, ymm{part}"));
        }
        match k {
            Gpr => {
                emit(format!("mov {{temp:e}}, dword ptr [{{x{p}}} + 64]"));
                emit("neg {temp:e}".into());
                emit("vmovd xmm14, {temp:e}".into());
                emit("vpbroadcastd ymm14, xmm14".into());
                emit(format!("vpaddd ymm{sum}, ymm{sum}, ymm14"));
            }
            Expanded => {} // signed, already centered
            _ => {
                emit(format!("vpbroadcastd ymm14, dword ptr [{{x{p}}} + 64]"));
                emit(format!("vpsubd ymm{sum}, ymm{sum}, ymm14"));
            }
        }
        emit(format!("vbroadcastss ymm14, dword ptr [{{x{p}}} + 68]"));
        emit(format!("vcvtdq2ps ymm{sum}, ymm{sum}"));
        emit(format!("vmulps ymm{sum}, ymm{sum}, ymm14"));
        emit(format!("vmulps ymm{sum}, ymm{sum}, ymm11"));
        emit(format!("vaddps ymm{p}, ymm{p}, ymm{sum}"));
        emit(format!("add {{x{p}}}, 72"));
    }
    finish(dst, name, k, n, b, scale + 32);
}

// A separate exact path. The two accumulators per input use 16-bit
// modular addition only where the final unsigned value is <= 61,200.
// Every *saturating* adjacent-pair product is bounded by 7,650.
fn split_bytes(dst: &mut String, n: usize) {
    let mut b = String::new();
    let mut emit = |s: String| writeln!(b, "    {s}").unwrap();
    for p in 0..n {
        emit(format!("vxorps xmm{p}, xmm{p}, xmm{p}"));
    }
    let constants = |base: usize, i: usize| {
        format!(
            "vpbroadcastd ymm{}, dword ptr [{{bytes}} + {}]",
            base + i,
            (i + 1) * 4
        )
    };
    emit("vpbroadcastd ymm12, dword ptr [{bytes}]".into());
    let flip = if n == 4 { 13 } else { 8 };
    // For four positions the eight integer sums occupy ymm4..11.
    // Reuse the unpack temporaries for constants after each last dot.
    if n < 4 {
        for i in 0..3 {
            emit(constants(flip, i));
        }
    }
    emit(".p2align 5".into());
    emit("2:".into());
    for i in 0..4 {
        emit(format!("vmovdqu ymm13, ymmword ptr [{{w}} + {}]", 32 * i));
        for j in 0..2 {
            if j == 1 {
                emit("vpsrlw ymm13, ymm13, 4".into());
            }
            emit("vpand ymm14, ymm13, ymm12".into());
            for p in 0..n {
                for high in 0..2 {
                    let sum = n + 2 * p + high;
                    let index = 4 * i + 2 * j + high;
                    emit(format!(
                        "vpbroadcastd ymm15, dword ptr [{{x{p}}} + {}]",
                        index * 4
                    ));
                    // Low activation bytes are unsigned. High bytes are signed.
                    // Both sign interpretations of 0..15 are identical.
                    let (u, s) = if high == 0 { (15, 14) } else { (14, 15) };
                    let product = if i == 0 && j == 0 { sum } else { 15 };
                    emit(format!("vpmaddubsw ymm{product}, ymm{u}, ymm{s}"));
                    if product != sum {
                        emit(format!("vpaddw ymm{sum}, ymm{sum}, ymm{product}"));
                    }
                }
            }
        }
    }
    if n == 4 {
        for i in 0..3 {
            emit(constants(flip, i));
        }
    }
    for p in 0..n {
        let (lo, hi) = (n + 2 * p, n + 2 * p + 1);
        emit(format!("vpxor ymm{lo}, ymm{lo}, ymm{flip}"));
        emit(format!("vpmaddwd ymm{lo}, ymm{lo}, ymm{}", flip + 1));
        emit(format!("vpmaddwd ymm{hi}, ymm{hi}, ymm{}", flip + 2));
        emit(format!("vpaddd ymm{lo}, ymm{lo}, ymm{hi}"));
    }
    emit("vmovups ymm13, ymmword ptr [{w} + 128]".into());
    for p in 0..n {
        let lo = n + 2 * p;
        emit(format!("vpbroadcastd ymm14, dword ptr [{{x{p}}} + 64]"));
        emit(format!("vpaddd ymm{lo}, ymm{lo}, ymm14"));
        emit(format!("vbroadcastss ymm14, dword ptr [{{x{p}}} + 68]"));
        emit(format!("vcvtdq2ps ymm{lo}, ymm{lo}"));
        emit(format!("vmulps ymm{lo}, ymm{lo}, ymm14"));
        emit(format!("vmulps ymm{lo}, ymm{lo}, ymm13"));
        emit(format!("vaddps ymm{p}, ymm{p}, ymm{lo}"));
        emit(format!("add {{x{p}}}, 72"));
    }
    finish(dst, "split", Split, n, b, 160);
}

fn finish(dst: &mut String, name: &str, k: Kind, n: usize, mut b: String, stride: usize) {
    let mut emit = |s: String| writeln!(b, "    {s}").unwrap();
    emit(format!("add {{w}}, {stride}"));
    emit("dec {count}".into());
    emit("jnz 2b".into());
    for p in 0..n {
        emit(format!(
            "vmovups ymmword ptr [{{out}} + {}], ymm{p}",
            32 * p
        ));
    }

    writeln!(dst, "#[target_feature(enable=\"avx2\")] #[inline(never)]").unwrap();
    writeln!(
        dst,
        "unsafe fn {name}{n}(w: *const u8, x: *const Input, groups: usize, out: *mut f32) {{"
    )
    .unwrap();
    writeln!(dst, "unsafe {{ core::arch::asm!(r#\"{b}\"#,").unwrap();
    writeln!(
        dst,
        "w = inout(reg) w => _, count = inout(reg) groups => _, out = in(reg) out,"
    )
    .unwrap();
    for p in 0..n {
        writeln!(dst, "x{p} = inout(reg) x.add({p} * groups) => _,").unwrap();
    }
    if k == Gpr {
        writeln!(dst, "temp = out(reg) _,").unwrap();
    }
    if k == Split {
        writeln!(dst, "bytes = in(reg) BYTE_CONSTANTS.as_ptr(),").unwrap();
    }
    if k == Shuffle {
        writeln!(dst, "swap = in(reg) SWAP.as_ptr(),").unwrap();
    }
    for i in 0..16 {
        writeln!(dst, "out(\"ymm{i}\") _,").unwrap();
    }
    writeln!(dst, "options(nostack)) }} }}").unwrap();
}

pub fn generate() -> String {
    let mut out = String::new();
    for n in [1, 2, 4] {
        split_bytes(&mut out, n);
    }
    for (name, kind) in [
        ("gpr", Gpr),
        ("direct", Direct),
        ("pipe", Pipe),
        ("shuffle", Shuffle),
        ("fold", Fold),
        ("expanded", Expanded),
    ] {
        for n in [1, 2, 4] {
            if kind != Fold || n != 4 {
                function(&mut out, name, kind, n);
            }
        }
    }
    out
}

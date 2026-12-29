// Both larger networks share the 128-wide rotary table. The optional 3B
// proposal weights are generated locally, independently of the Pi assets.
use std::{env, fs, path::PathBuf};
mod build_ports;
mod build_vnni;
#[allow(dead_code)]
#[path = "src/qwen4/portable.rs"]
mod portable;
#[allow(dead_code)]
#[path = "src/qwen4/rounding.rs"]
mod rounding;

fn main() {
    println!("cargo:rustc-check-cfg=cfg(pillm_nuc)");
    println!("cargo:rustc-cfg=pillm_nuc");
    // Keep the Linux worker/driver adapter out of both the EFI and regular builds.
    println!("cargo:rustc-check-cfg=cfg(nuc_gpu_lab)");
    if env::var_os("CARGO_FEATURE_HOST_GPU").is_some()
        && env::var("CARGO_CFG_TARGET_OS").as_deref() == Ok("linux")
        && env::var("CARGO_CFG_TARGET_ARCH").as_deref() == Ok("x86_64")
    {
        println!("cargo:rustc-cfg=nuc_gpu_lab");
    }
    println!("cargo:rerun-if-changed=build.rs");
    const HEAD: usize = 128;
    const CTX: usize = 4096;
    let mut rope = Vec::with_capacity(CTX * HEAD * 4);
    for t in 0..CTX {
        for j in 0..HEAD / 2 {
            let angle = t as f64 * 1e6_f64.powf(-(2. * j as f64) / HEAD as f64);
            let (s, c) = angle.sin_cos();
            rope.extend_from_slice(&(c as f32).to_le_bytes());
            rope.extend_from_slice(&(s as f32).to_le_bytes());
        }
    }
    let out = PathBuf::from(env::var_os("OUT_DIR").unwrap());
    fs::write(out.join("rope-128.bin"), rope).unwrap();

    if env::var_os("CARGO_FEATURE_QWEN4").is_some() {
        println!("cargo:rerun-if-env-changed=NUC_Q4_LIBM");
        println!("cargo:rerun-if-changed=src/qwen4/portable.rs");
        println!("cargo:rerun-if-changed=src/qwen4/rounding.rs");
        println!("cargo:rustc-check-cfg=cfg(q4_midpoint)");
        let mut data = Vec::new();
        if let Some(file) = env::var_os("NUC_Q4_LIBM").map(PathBuf::from) {
            assert!(file.is_absolute(), "NUC_Q4_LIBM requires an absolute path");
            println!("cargo:rerun-if-changed={}", file.display());
            data = fs::read(file).expect("read Qwen4 math profile");
            // Offsets count 16-bit entries, one directory per sign and function.
            let header = rounding::HEADER;
            let mut near = true;
            assert!(data.len() >= header && data.len() <= 16 << 20 && data.len() % 2 == 0);
            let mut last = 0;
            for (g, bytes) in data[..header].chunks_exact(4).enumerate() {
                let next = 2 * u32::from_le_bytes(bytes.try_into().unwrap()) as usize;
                assert!(last <= next && next <= data.len() - header && (g != 0 || next == 0));
                let words = data[header + last..header + next]
                    .chunks_exact(2)
                    .map(|pair| u16::from_le_bytes([pair[0], pair[1]]) >> 1);
                let mut prev = None;
                for key in words {
                    assert!(prev.is_none_or(|p| p < key), "unordered Qwen4 math keys");
                    prev = Some(key);
                    // Offset g closes group g-1. Only the two exp
                    // directories (positive, negative) apply to sigmoid.
                    if g <= 2 * rounding::GROUPS && near {
                        let group = g - 1;
                        let sign = (group / rounding::GROUPS) as u32;
                        let mag = rounding::BEGIN
                            + (group % rounding::GROUPS) as u32 * rounding::WIDTH
                            + u32::from(key);
                        let x = f32::from_bits((sign << 31) | mag);
                        near = portable::may_correct(x);
                    }
                }
                last = next;
            }
            assert_eq!(last, data.len() - header);
            if near {
                println!("cargo:rustc-cfg=q4_midpoint");
            }
        }
        fs::write(out.join("q4-math.bin"), data).unwrap();
    }
    println!("cargo:rerun-if-changed=build_ports.rs");
    fs::write(out.join("avx2_ports.rs"), build_ports::generate()).unwrap();
    println!("cargo:rerun-if-changed=build_vnni.rs");
    fs::write(out.join("vnni.rs"), build_vnni::generate()).unwrap();

    println!("cargo:rerun-if-env-changed=NUC_GUIDE3");
    let mut guide = Vec::new();
    if let Some(path) = env::var_os("NUC_GUIDE3") {
        let path = PathBuf::from(path);
        assert!(path.is_absolute(), "NUC_GUIDE3 must be an absolute path");
        println!("cargo:rerun-if-changed={}", path.display());
        guide = fs::read(path).expect("read NUC_GUIDE3");
        validate_head(&guide, 4096);
    }
    fs::write(out.join("guide-3b.bin"), &guide).unwrap();

    // Optional, local Python/mixed first-token guide. Standard builds
    // keep the original model and do not require a second set of weights.
    println!("cargo:rerun-if-env-changed=NUC_MIX_GUIDE");
    let mut mixed = Vec::new();
    if let Some(path) = env::var_os("NUC_MIX_GUIDE") {
        let path = PathBuf::from(path);
        assert!(
            path.is_absolute() && !guide.is_empty(),
            "NUC_MIX_GUIDE requires NUC_GUIDE3"
        );
        println!("cargo:rerun-if-changed={}", path.display());
        mixed = fs::read(path).expect("read NUC_MIX_GUIDE");
        validate_head(&mixed, 4096);
    }
    println!("cargo:rerun-if-env-changed=NUC_MIX_DEP2");
    let mut second = Vec::new();
    if let Some(path) = env::var_os("NUC_MIX_DEP2") {
        let path = PathBuf::from(path);
        assert!(
            path.is_absolute() && !mixed.is_empty() && env::var_os("NUC_STEP_HEADS").is_some(),
            "NUC_MIX_DEP2 requires absolute path, NUC_MIX_GUIDE and NUC_STEP_HEADS"
        );
        println!("cargo:rerun-if-changed={}", path.display());
        second = fs::read(path).expect("read NUC_MIX_DEP2");
        validate_head(&second, 6144);
    }
    fs::write(out.join("mix-3b.bin"), mixed).unwrap();
    fs::write(out.join("mix-dep2.bin"), second).unwrap();

    // A separate, opt-in local directory. No model or executable provided
    // by the network peer can enable the extra heads.
    println!("cargo:rerun-if-env-changed=NUC_STEP_HEADS");
    let folder = env::var_os("NUC_STEP_HEADS").map(PathBuf::from);
    for (name, cols) in [
        ("ind2", 4096),
        ("ind3", 4096),
        ("dep2", 6144),
        ("dep3", 8192),
    ] {
        let mut bytes = Vec::new();
        if let Some(dir) = &folder {
            assert!(
                dir.is_absolute() && !guide.is_empty(),
                "NUC_STEP_HEADS requires an absolute path and NUC_GUIDE3"
            );
            let path = dir.join(format!("{name}.bin"));
            println!("cargo:rerun-if-changed={}", path.display());
            bytes = fs::read(path).expect("read NUC_STEP_HEADS head");
            validate_head(&bytes, cols);
        }
        fs::write(out.join(format!("{name}.bin")), bytes).unwrap();
    }
}

fn validate_head(guide: &[u8], cols: usize) {
    let mut pos = 0;
    for weights in [cols * 256, 256 * 1024] {
        pos += weights / 2;
        let end = pos + weights / 8;
        let scales = guide.get(pos..end).expect("truncated 3B guide");
        assert!(
            scales
                .chunks_exact(4)
                .all(|b| f32::from_le_bytes(b.try_into().unwrap()).is_finite()),
            "non-finite 3B guide scale"
        );
        pos = end;
    }
    assert_eq!(guide.len(), pos + 1024 * 4, "wrong 3B guide length");
    let mut seen = std::collections::BTreeSet::new();
    for (i, bytes) in guide[pos..].chunks_exact(4).enumerate() {
        let id = u32::from_le_bytes(bytes.try_into().unwrap());
        if i == 1023 {
            assert_eq!(id, u32::MAX, "missing abstention");
        } else {
            assert!(id < 151665 && seen.insert(id), "invalid 3B guide class");
        }
    }
}

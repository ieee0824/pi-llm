// Both larger networks share the 128-wide rotary table. The optional 3B
// proposal weights are generated locally, independently of the Pi assets.
use std::{env, fs, path::PathBuf};
mod build_ports;

fn main() {
    println!("cargo:rustc-check-cfg=cfg(pillm_nuc)");
    println!("cargo:rustc-cfg=pillm_nuc");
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
    println!("cargo:rerun-if-changed=build_ports.rs");
    fs::write(out.join("avx2_ports.rs"), build_ports::generate()).unwrap();

    println!("cargo:rerun-if-env-changed=NUC_GUIDE3");
    let mut guide = Vec::new();
    if let Some(path) = env::var_os("NUC_GUIDE3") {
        let path = PathBuf::from(path);
        assert!(path.is_absolute(), "NUC_GUIDE3 must be an absolute path");
        println!("cargo:rerun-if-changed={}", path.display());
        guide = fs::read(path).expect("read NUC_GUIDE3");
        let mut pos = 0;
        for weights in [4096 * 256, 256 * 1024] {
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
    fs::write(out.join("guide-3b.bin"), guide).unwrap();
}

// The 1.5B network needs only its own rotary table at build time.
// Do not pull the 3 GB snapshot into the EFI build or change the Pi assets.
use std::{env, fs, path::PathBuf};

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
}

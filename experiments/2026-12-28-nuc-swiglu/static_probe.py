"""Build isolated objects using the EFI compiler, source and SSE2 target."""
from pathlib import Path
import os
import shutil
import subprocess

HERE=Path(__file__).resolve().parent
ROOT=HERE.parents[1]
WORK=ROOT/"build/nuc/swiglu"
TARGET=ROOT/"build/nuc/target"


def sources(dst):
    activation=(ROOT/"ja/sarashina/src/activation.rs").read_text()
    net=(ROOT/"ja/sarashina/src/qwen/net.rs").read_text()
    act=activation[activation.index("#[inline(always)]\nfn exp_parts"):]
    act=act.replace('#[cfg(any(feature = "gate-2", feature="qwen", test))]','')
    combine=net[net.index("pub(crate) fn combine<"):net.index("fn rotate(")]
    scalar=net[net.index("pub(crate) fn activate_slice("):net.index("pub(crate) fn interrupted(")]
    (dst/"net.rs").write_text(act+combine+scalar)
    shutil.copyfile(ROOT/"nuc/src/swiglu/math.rs",dst/"candidate.rs")
    shutil.copyfile(ROOT/"nuc/src/wide_exp.rs",dst/"wide_exp.rs")


def build():
    proj=WORK/"obj"
    proj.mkdir(exist_ok=True,parents=True)
    sources(proj)
    (proj/"Cargo.toml").write_text("""[package]
name="gate-probe"
version="0.0.0"
edition="2021"
publish=false
[lib]
path="lib.rs"
[profile.release]
codegen-units=1
panic="abort"
""")
    (proj/"lib.rs").write_text("""#![no_std]
#![allow(unexpected_cfgs,dead_code)]
mod net;
mod candidate;
mod wide_exp;
use candidate::Row;
#[no_mangle]
pub fn reference(g:&mut Row,u:&Row) {
    net::activate_slice(g);
    net::combine::<true>(g,u);
}
#[no_mangle]
pub fn sse(g:&mut Row,u:&Row) {candidate::narrow(g,u)}
#[no_mangle]
pub unsafe fn one(g:&mut Row,u:&Row) {candidate::wide::<1>(g,u)}
#[no_mangle]
pub unsafe fn two(g:&mut Row,u:&Row) {candidate::wide::<2>(g,u)}
""")
    cmd=["cargo","+nightly-2026-02-12","rustc","--release","--offline","-j","1",
         "-Zjson-target-spec","-Zbuild-std=core","-Zbuild-std-features=compiler-builtins-mem",
         "--target",str(TARGET.parent/"x64-sse2.json"),"--target-dir",str(TARGET),
         "--","--emit=obj"]
    subprocess.run(cmd,cwd=proj,check=True)
    obj=max((TARGET/"x64-sse2/release/deps").glob("gate_probe-*.o"),key=lambda p:p.stat().st_mtime)
    with (WORK/"isolate.s").open("w") as f:
        subprocess.run(["llvm-objdump","-d","--demangle","--x86-asm-syntax=intel",
            "--no-show-raw-insn",obj],stdout=f,check=True)


if __name__=="__main__":
    build()

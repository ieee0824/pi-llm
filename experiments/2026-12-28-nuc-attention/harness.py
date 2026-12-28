"""Compile with the guest's scalar dot, exp and BF16 expansion as the oracle."""
from pathlib import Path
import shutil
import subprocess
import os

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
WORK = ROOT/"build/nuc/attention"


def oracle():
    text = (ROOT/"ja/sarashina/src/qwen/net.rs").read_text()
    start = text.index("    fn scalar(")
    stop = text.index("\n    }\n}",start)
    expand = text[text.index("fn expand(x: u16)"):text.index("\nimpl Attn {")]
    return """use crate::{attention::{CacheRow,Row,Scores},net::exp};
const REPEAT:usize=8;
const HEAD:usize=128;
const ATTN_SCALE:f32=1./core::f32::consts::SQRT_2/8.;
#[inline(always)]
""" + expand + """
struct Attn<'a> {scores:&'a mut Scores}
impl Attn<'_> {
""" + text[start:stop] + """
    }
}
#[inline(never)]
pub fn run(keys:&[CacheRow],values:&[CacheRow],query:&[Row],dest:&mut [Row],scores:&mut Scores){
    Attn{scores}.scalar(keys,values,query,dest);
}
"""


def sources(dst):
    shutil.copy(HERE/"cases.rs", dst)
    shutil.copy(ROOT/"nuc/src/wide_exp.rs", dst)
    shutil.copy(ROOT/"nuc/src/attention/kernels.rs",dst/"attention.rs")
    (dst/"reference.rs").write_text(oracle())


def build():
    fixture=WORK/"host"
    dst=fixture/"src"
    dst.mkdir(parents=True,exist_ok=True)
    sources(dst)
    shutil.copy(HERE/"bench.rs",dst/"main.rs")
    exp = (ROOT/"ja/sarashina/src/activation.rs").read_text()
    part = exp[exp.index("#[inline(always)]\nfn exp_parts"):exp.index("// Independent Horner")]
    (dst/"net.rs").write_text(part)
    (fixture/"Cargo.toml").write_text("""[package]
name="attention-rows"
version="0.0.0"
edition="2021"
publish=false
[profile.release]
codegen-units=1
debug=false
""")
    target=WORK.parent/"x86-test"
    command=["cargo","+nightly-2026-02-12","build","--offline","-j","1","-Zbuild-std",
             "--target","x86_64-apple-darwin","--release","--target-dir",target]
    subprocess.run(command,cwd=fixture,check=True,env=dict(os.environ,CARGO_PROFILE_RELEASE_PANIC="unwind"))
    exe=target/"x86_64-apple-darwin/release/attention-rows"
    with (WORK/"host-dis.s").open("w") as out:
        subprocess.run(["llvm-objdump","-d","--no-show-raw-insn","--x86-asm-syntax=intel",exe],
                       stdout=out,check=True)
    with (WORK/"host.csv").open("w") as out:
        subprocess.run([exe],stdout=out,check=True)


if __name__=="__main__":
    build()

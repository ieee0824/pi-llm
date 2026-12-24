"""Apply only in a temporary tree. Test the host crate and emit full ARM assembly."""
from pathlib import Path
import hashlib
import os
import platform
import re
import shutil
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
PROJECT = Path("ja/sarashina")
FEATURES = """attn-2 attn-4 attn-clock collect collect-words dev dev-fast direct dual-lut dual-q4
eager gate-2 gate-4 gate-clock gqa kv-fast kv-k8v7 kv-vfp pack-lanes pair-q4 pitch prefix-cache
prepack qpu quad-q4 row-index scale-ahead scale-banks scale-cache scale-lut scale-words sd-4 sd-8
tmu-ahead unpack-4 usb verify-arm verify-pld workers-12""".split()


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def test(source, tmp, arm, stage):
    env = dict(os.environ, SARA_ASSETS=str(ROOT / "build/sarashina/dev-kv2048/assets"))
    cli = ["rustc", *(["+nightly-2026-02-12"] if arm else []), "--edition=2021",
           "--crate-name", "sarashina_zero", "-C", "opt-level=3", "-C", "codegen-units=1"]
    for name in FEATURES:
        cli.extend(["--cfg", f'feature="{name}"'])
    if arm:
        target = "armv6-none-eabihf"
        deps = ROOT / "build/sarashina/dev-kv2048/target" / target / "release/deps"
        cli.extend(["--target", target, "--crate-type=lib", "-C", "panic=abort", "-C",
                    "target-cpu=arm1176jzf-s", "-L", f"dependency={deps}"])
        for lib in ("core", "compiler_builtins"):
            files = list(deps.glob(f"lib{lib}-*.rlib"))
            assert len(files) == 1, files
            cli.extend(["--extern", f"{lib}={files[0]}"])
        output = tmp / f"{stage}.s"
        subprocess.run([*cli, "--emit=asm", "src/lib.rs", "-o", str(output)],
                       env=env, cwd=source, check=True)
        text = output.read_text()
        for op in ("vdiv.f32", "vmul.f32", "vdiv.f64", "vfma.f32"):
            print(f"ARM {stage} {op} static={len(re.findall('(?m)^' + chr(9) + re.escape(op) + chr(9), text))}")
        print(f"ARM {stage} asm bytes={len(text)}")
    else:
        clt = Path("/Library/Developer/CommandLineTools")
        if platform.system() == "Darwin" and (clt / "usr/bin/clang").exists():
            env["SDKROOT"] = str(clt / "SDKs/MacOSX.sdk")
            cli += ["-C", f"linker={clt}/usr/bin/clang", "-C", f"link-arg=-B{clt}/usr/bin"]
        output = tmp / f"test_{stage}"
        subprocess.run([*cli, "--test", "src/lib.rs", "-o", str(output)], env=env, cwd=source, check=True)
        subprocess.run([str(output), "--test-threads=1"], cwd=source, env=env, check=True)


def main():
    patch = HERE / "constant-5040.patch"
    print("script", digest(HERE / "smoke.py"), "patch", digest(patch))
    print("features", " ".join(FEATURES))
    print(subprocess.check_output(["rustc", "--version"], text=True).strip())
    print(subprocess.check_output(["rustc", "+nightly-2026-02-12", "--version"], text=True).strip())
    with tempfile.TemporaryDirectory() as location:
        tmp = Path(location)
        src = tmp / PROJECT
        shutil.copytree(ROOT / PROJECT / "src", src / "src")
        for name in sorted((src / "src").glob("*.rs")):
            print(digest(name), name.name)
        for stage in ("original", "candidate"):
            if stage == "candidate":
                subprocess.run(["patch", "-f", "-F", "0", "-p1", "-i", str(patch)], cwd=tmp, check=True)
            print(stage, digest(src / "src/net.rs"), flush=True)
            test(src, tmp, False, stage)
            test(src, tmp, True, stage)


if __name__ == "__main__":
    main()

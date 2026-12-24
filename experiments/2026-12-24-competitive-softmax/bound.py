"""Bound the reduced argument by monotonic intervals, check a second Horner form,
and optionally inspect isolated ARM1176 functions without linking or running them."""
import os
from pathlib import Path
import platform
import re
import subprocess
import sys
import tempfile
from run import HERE, ROOT, SRC, read, func


def asm(p, parts, exact):
    target = "armv6-none-eabihf"
    deps = ROOT / "build/sarashina/dev-kv2048/target" / target / "release/deps"
    swapped = exact.replace("r / 5040.0", "r * (1.0f32 / 5040.0)")
    assert exact != swapped
    for name, code in [("divide", exact), ("multiply", swapped)]:
        source = "#![no_std]\n" + parts + "\n#[no_mangle]\npub " + code + "\n"
        (p / "kernel.rs").write_text(source)
        cli = ["rustc", "+nightly-2026-02-12", "--edition=2021", "--target", target,
               "--crate-type=lib", "-C", "opt-level=3", "-C", "panic=abort",
               "-C", "target-cpu=arm1176jzf-s", "-C", "codegen-units=1", "-L", f"dependency={deps}"]
        for lib in ("core", "compiler_builtins"):
            candidates = sorted(deps.glob(f"lib{lib}-*.rlib"))
            assert len(candidates) == 1, candidates
            cli += ["--extern", f"{lib}={candidates[0]}"]
        subprocess.run([*cli, "--emit=asm", "kernel.rs", "-o", "kernel.s"], check=True, cwd=p)
        text = (p / "kernel.s").read_text()
        body = text[text.index("exp:\n"):text.index(".Lfunc_end0:")]
        ops = re.findall(r"^\s+(v[a-z0-9.]+)\s+", body, flags=re.M)
        print("arm", name, " ".join(ops), flush=True)
        print(body, flush=True)
        assert ops.count("vdiv.f32") == int(name == "divide")
        assert not any(ins.startswith(("vfma", "vfms")) for ins in ops)


def main():
    read(HERE / "bound.py")
    src = read(SRC / "net.rs")
    parts = func(src, "exp_parts")
    exact = func(src, "exp")
    with tempfile.TemporaryDirectory() as d:
        p = Path(d)
        if "--arm" in sys.argv:
            asm(p, parts, exact)
            return
        (p / "check.rs").write_text("\n".join([parts, exact, read(HERE / "bound.rs")]))
        env = dict(os.environ)
        cli = ["rustc", "--edition=2021", "-C", "opt-level=3"]
        clt = Path("/Library/Developer/CommandLineTools")
        if platform.system() == "Darwin" and (clt / "usr/bin/clang").exists():
            env["SDKROOT"] = str(clt / "SDKs/MacOSX.sdk")
            cli.extend(["-C", f"linker={clt}/usr/bin/clang", "-C", f"link-arg=-B{clt}/usr/bin"])
        subprocess.run([*cli, "check.rs", "-o", "check"], env=env, cwd=p, check=True)
        subprocess.run([str(p / "check")], cwd=p, check=True)


if __name__ == "__main__":
    main()

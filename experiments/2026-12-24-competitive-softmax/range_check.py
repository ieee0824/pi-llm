"""Compile the two Horner polynomials directly from net.rs. No FMA or fast-math."""
import os
import platform
import subprocess
import tempfile
from pathlib import Path
from run import HERE, SRC, read, func


def main():
    read(HERE / "range_check.py")
    src = read(SRC / "net.rs")
    exact = func(src, "exp")
    polynomial = exact[exact.index("    let p ="):exact.index("    scale * p")]
    assert polynomial.count("r / 5040.0") == 1
    alt = polynomial.replace("r / 5040.0", "r * (1.0f32 / 5040.0)")
    code = "\n".join([func(src, "exp_parts"), exact,
        "fn original(r:f32)->f32 {", polynomial, "p }",
        "fn approximate(r:f32)->f32 {", alt, "p }", read(HERE / "range_check.rs")])
    with tempfile.TemporaryDirectory() as directory:
        p = Path(directory)
        (p / "check.rs").write_text(code)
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

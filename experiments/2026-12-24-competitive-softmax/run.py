"""Use the project's exp and normalization fragments in a temporary host build."""
from pathlib import Path
import hashlib
import os
import platform
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
SRC = ROOT / "ja/sarashina/src"


def read(file):
    data = file.read_bytes()
    print(hashlib.sha256(data).hexdigest(), file.relative_to(ROOT), flush=True)
    return data.decode()


def func(src, name):
    start = src.index(f"fn {name}(")
    return src[start:src.index("\n}", start) + 2]


def run():
    print(platform.system(), platform.machine(), subprocess.check_output(["rustc", "--version"], text=True).strip())
    read(HERE / "run.py")
    net = read(SRC / "net.rs")
    kv = read(SRC / "kv_fast.rs")
    exp = func(net, "exp")
    assert exp.count("r / 5040.0") == 1
    modified = exp.replace("fn exp(x: f32)", "fn exp_by(x: f32, mut div: impl FnMut(f32) -> f32)")
    modified = modified.replace("r / 5040.0", "div(r)")
    start = kv.index("let peak = live.iter().copied().fold(")
    end = kv.index("*z /= den as f32;", start)
    reference = kv[start:kv.index("}", end) + 1]
    code = "\n".join([func(net, "exp_parts"), exp, modified,
                      "fn normalize(live: &mut [f32]) {", reference, "}", read(HERE / "divide.rs")])
    with tempfile.TemporaryDirectory() as directory:
        p = Path(directory)
        (p / "divide.rs").write_text(code)
        env = dict(os.environ)
        cli = ["rustc", "--edition=2021", "-C", "opt-level=3"]
        clt = Path("/Library/Developer/CommandLineTools")
        if platform.system() == "Darwin" and (clt / "usr/bin/clang").exists():
            env["SDKROOT"] = str(clt / "SDKs/MacOSX.sdk")
            cli += ["-C", f"linker={clt}/usr/bin/clang", "-C", f"link-arg=-B{clt}/usr/bin"]
        subprocess.run([*cli, "divide.rs", "-o", "divide"], cwd=p, env=env, check=True)
        subprocess.run([str(p / "divide")], cwd=p, check=True)


if __name__ == "__main__":
    run()

"""Execute the alias study with the existing CPU reference. No GPU access."""
import argparse
import os
from pathlib import Path
import re
import subprocess as sp
import sys
import tempfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
REUSE = HERE.parent / "2026-12-28-nuc-igpu-reuse"


def check_output(data):
    scores = 0
    for line in data.decode("ascii").splitlines():
        match = re.fullmatch(r"set=[01] n=([1-4]) shared=([01]) rows=([0-9]+) "
                             r"bits=ok loads=ok stores=ok clamp=ok", line)
        if not match:
            raise ValueError("unexpected test output")
        n, shared, count = map(int, match.groups())
        if n == 1 or shared:
            scores += count
    if scores != 2 * (4 + 2 + 3 + 4) * 151936:
        raise ValueError("incomplete candidate coverage")
    return scores


def run(exe, name):
    # Remove only the temporary input and CPU references created for this run.
    with tempfile.TemporaryDirectory(dir=exe.parent) as tmp:
        src, out = (Path(tmp) / f"check.{ext}" for ext in ("in", "data"))
        sp.run([sys.executable, "-I", "-B", REUSE/"fixture.py", src] +
               (["--reserve"] if name == "reserve" else []), check=True)
        sp.run(["cargo", "+nightly-2026-02-12", "test", "--locked", "--release", "-j1",
                "--lib", "--manifest-path", "nuc/Cargo.toml", "--target-dir",
                "build/nuc/igpu-speed/target", "--features", "native-reuse", "--",
                "--ignored", "--exact", "panel::eu_head::tests::export_reuse_fixture",
                "--test-threads=1"], check=True, cwd=ROOT, stdout=sys.stderr,
               env=dict(os.environ, NUC_REUSE_IN=str(src), NUC_REUSE_OUT=str(out)))
        result = sp.check_output([exe, out])
        if result != (REUSE/f"{name}-eu.log").read_bytes():
            raise ValueError("host projection differs")
        print(name, "matched_reference=1", f"candidate_scores={check_output(result)}", flush=True)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("executable", type=Path, help="sequential host executable")
    args = p.parse_args()
    for name in ("dev", "reserve"):
        run(args.executable.resolve(), name)

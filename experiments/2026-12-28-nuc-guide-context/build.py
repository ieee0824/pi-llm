"""Use the same teacher format, training and packing as the extension heads."""
from hashlib import sha256
from pathlib import Path
import shutil
import subprocess
import sys

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
BASE = HERE.parent / "2026-12-28-nuc-3b-multistep"
BUILD = ROOT / "build/nuc/guide-context"


def replace(s, before, after):
    assert s.count(before) == 1, before
    return s.replace(before, after)


def build():
    BUILD.mkdir(parents=True, exist_ok=True)
    subprocess.run(["bash", BASE/"build.sh"], check=True, cwd=ROOT)
    trainer = BUILD.parent/"multistep/trainer"
    ops = replace((trainer/"ops.go").read_text(), "rand.NewPCG(42, 15)", "rand.NewPCG(seed, 15)")
    (BUILD/"ops.go").write_text(ops)
    raw = (BASE/"fit.go").read_text()
    reader = raw[:raw.index("// After predicting")] + raw[raw.index("func (c *corpus) collect"):raw.index("func selfTest")]
    for name in ("crypto/sha256", "fmt", "slices", "time"):
        reader = replace(reader, f'\t"{name}"\n', "")
    reader = replace(reader, "dir string, offset int, conditioned bool) {", "dir string) {\n\tconst offset = 2")
    reader = replace(reader, "c.appendRequest(rows, offset, conditioned)", "c.appendRequest(rows)")
    (BUILD/"reader.go").write_text(reader)
    shutil.copy(HERE/"lag.go", BUILD)
    shutil.copy(trainer/"product_darwin.go", BUILD)
    subprocess.run(["go", "build", "-buildvcs=false", "-p", "1", "-tags=nuc_context,nuc_multistep",
                    "-o", "fit", "lag.go", "reader.go", "ops.go", "product_darwin.go"], cwd=BUILD, check=True)
    subprocess.run([BUILD/"fit", "test"], check=True)


def train(src, dst):
    assert (src/"ids.json").read_bytes() == (BASE/"train.ids.json").read_bytes()
    digest = sha256()
    with (src/"records.bin").open("rb") as f:
        while chunk := f.read(1 << 20):
            digest.update(chunk)
    assert digest.hexdigest() == "f8e997886aba7b56751c4426ca3d1b59b64b64b3005abe51a12a7581329b5364"
    dst.mkdir(exist_ok=True)
    for seed in (42, 43):
        for lag in range(3):
            name = f"lag{lag}-{seed}"
            with (BUILD/f"{name}.log").open("x") as out:
                subprocess.run([BUILD/"fit", src, dst, str(lag), str(seed)], stdout=out, check=True)
            print((BUILD/f"{name}.log").read_text().splitlines()[-1], flush=True)


if __name__ == "__main__":
    if len(sys.argv) == 1:
        build()
    elif len(sys.argv) == 3:
        train(*map(Path, sys.argv[1:]))
    else:
        raise SystemExit("build.py [source-teacher-directory destination-for-weights]")

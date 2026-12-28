"""Build and train serially. Data and weights live outside the source checkout."""
from collections import Counter
import hashlib
import json
from pathlib import Path
import shutil
import struct
import subprocess
import sys

HERE = Path(__file__).resolve().parent
BASE = HERE.parent/"2026-12-28-nuc-3b-multistep"
ROOT = HERE.parents[1]
WORK = ROOT/"build/nuc/guide-layers"
MODES = "FEMDZC"
SEEDS = (42,43)
GUIDE = ROOT/"build/nuc/coder3b/train/guide.bin"
OLD = "d4223daedebaf5a5303bfc8ad2f65e2d1216d015344c0b2beb2b82b7bc4d2a03"


def build():
    WORK.mkdir(parents=True,exist_ok=True)
    subprocess.run(["bash",BASE/"build.sh"],cwd=ROOT,check=True)
    src = WORK.parent/"multistep/trainer"
    code = (src/"ops.go").read_text()
    assert code.count("rand.NewPCG(42, 15)") == 1
    (WORK/"ops.go").write_text(code.replace("rand.NewPCG(42, 15)", "rand.NewPCG(seed, 15)"))
    shutil.copy(src/"product_darwin.go",WORK)
    shutil.copy(HERE/"layers.go",WORK)
    subprocess.run(["go","build","-buildvcs=false","-p","1","-tags=nuc_layers","-o","fit",
                    "layers.go","ops.go","product_darwin.go"],cwd=WORK,check=True)
    subprocess.run([WORK/"fit","test"],check=True)


def verify(directory, logdir=WORK, train=False):
    assert hashlib.sha256(GUIDE.read_bytes()).hexdigest() == OLD
    answers = BASE/"train.ids.json"
    counts = Counter(t for seq in json.loads(answers.read_text()) for t in seq[1:])
    assert sum(counts.values()) == 25882
    classes = sorted(range(151665), key=lambda x: (-counts[x],x))[:1023]+[0xffffffff]
    if train:
        with (directory/"layers.bin").open("rb") as f:
            digest = hashlib.file_digest(f, "sha256").hexdigest()
            assert (logdir/"capture.log").read_text().endswith(f"bytes={25882*40976} sha256={digest}\n")
    for seed in SEEDS:
        for mode in MODES:
            tag = f"{mode}-{seed}"
            path, log = directory/f"{tag}.bin", logdir/f"{tag}.log"
            if train and not path.exists():
                with log.open("x") as out:
                    subprocess.run([WORK/"fit", directory, answers, mode, str(seed)],stdout=out,check=True)
            data = path.read_bytes()
            feat = 8192 if mode == "C" else 4096
            assert len(data) == (feat+1024)*256*5//8 + 4096
            assert list(struct.unpack("<1024I",data[-4096:])) == classes
            digest = hashlib.sha256(data).hexdigest()
            lines = log.read_text().splitlines()
            assert len(lines) == 18
            assert lines[0] == f"head={tag} features={feat} rows=25882 hidden=256 seed={seed},15"
            for i,line in enumerate(lines[1:-1],1):
                assert line.startswith(f"epoch={i} training_token_hits=") and line.endswith("/25882")
            assert lines[-1].startswith(f"head={tag} bytes={len(data)} sha256={digest} ")
            print(lines[-1],flush=True)
            if tag == "F-42":
                assert digest == OLD


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("enable assertions")
    if len(sys.argv) == 1:
        build()
    else:
        verify(Path(sys.argv[1]), train=True)

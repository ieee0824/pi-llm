"""Use the archived exact model's optimizer, features, labels and packing."""
from collections import Counter
from hashlib import sha256
import json
import math
from pathlib import Path
import shutil
import struct
import subprocess
import sys

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
WORK = ROOT / "build/nuc/guide-targets"
BASE = HERE.parent / "2026-12-28-nuc-3b-multistep"
HISTORY = HERE.parent / "2026-12-28-nuc-guide-context"
NAMES = [f"{variant}-{seed}" for seed in (42,43) for variant in ("TN","GN","TD","GD")]


def sub(source, old, new):
    assert source.count(old)==1, old
    return source.replace(old, new)


def build():
    WORK.mkdir(exist_ok=True, parents=True)
    subprocess.run(["bash", BASE/"build.sh"], check=True, cwd=ROOT)
    trainer = WORK.parent/"multistep/trainer"
    # Import the corpus unchanged. Each teacher row contains the state that
    # emitted the current token, its embedding, and the next token's labels.
    data = (trainer/"fit.go").read_text().split("func selfTest()")[0]
    for pkg in ("crypto/sha256","fmt","slices","time"):
        data = sub(data, f'\t"{pkg}"\n', "")
    (WORK/"reader.go").write_text(data)
    source = (trainer/"ops.go").read_text()
    for a,b in [
        ("rand.NewPCG(42, 15)", "rand.NewPCG(seed, 15)"),
        ("mid[i] = max(0, v)", "mid[i] = activate(v)"),
        ("if v <= 0 {\n\t\t\t\t\tdx[j] = 0\n\t\t\t\t}", "dx[j] = backward(v, dx[j])"),
        ("p[labels[c.y[i]]] -= .9\n\t\t\t\tp[labels[c.runner[i]]] -= .1",
         "target(p, labels[c.y[i]], labels[c.runner[i]])"),
    ]:
        source = sub(source,a,b)
    (WORK/"ops.go").write_text(source)
    shutil.copy(HERE/"targets.go", WORK)
    shutil.copy(trainer/"product_darwin.go", WORK)
    files = ["reader.go","ops.go","targets.go","product_darwin.go"]
    subprocess.run(["go","build","-p","1","-buildvcs=false","-o","fit",*files],cwd=WORK,check=True)
    subprocess.run(["go","vet",*files],cwd=WORK,check=True)
    subprocess.run([WORK/"fit","test"],check=True)


def verify(folder, logs=WORK):
    ids = json.loads((BASE/"train.ids.json").read_text())
    freq = Counter(t for seq in ids for t in seq[1:])
    assert len(ids)==320 and sum(freq.values())==25882
    classes = sorted(range(151665), key=lambda t: (-freq[t], t))[:1023]+[0xffffffff]
    for name in NAMES:
        data = (folder/(name+".bin")).read_bytes()
        log = (logs/(name+".log")).read_text()
        assert len(data)==823296 and list(struct.unpack("<1024I",data[-4096:]))==classes
        for start,size in [(0,4096*256),(4096*256*5//8,1024*256)]:
            scales = data[start+size//2:start+size*5//8]
            assert all(math.isfinite(v) for (v,) in struct.iter_unpack("<f",scales))
        lines = log.splitlines()
        assert len(lines)==18 and lines[0]==f"head={name} features=4096 hidden=256 rows=25882 epochs=16 seed={name[-2:]},15"
        for i,line in enumerate(lines[1:-1],1):
            assert line.startswith(f"epoch={i} training_token_hits=") and line.endswith("/25882")
            assert 0 <= int(line.split("=")[-1].split("/")[0]) <= 25882
        assert lines[-1].startswith(f"head={name} bytes={len(data)} sha256={sha256(data).hexdigest()} ")
    print("verified eight variants, classes, shapes, scales, 128 epochs and hashes",flush=True)


def train(src, dest):
    assert (src/"ids.json").read_bytes()==(BASE/"train.ids.json").read_bytes()
    h=sha256()
    with (src/"records.bin").open("rb") as f:
        while part:=f.read(1<<20):
            h.update(part)
    assert h.hexdigest()=="f8e997886aba7b56751c4426ca3d1b59b64b64b3005abe51a12a7581329b5364"
    dest.mkdir(exist_ok=True)
    for name in NAMES:
        with (WORK/(name+".log")).open("x") as out:
            subprocess.run([WORK/"fit",src,dest,*name.split("-")],stdout=out,check=True)
        print((WORK/(name+".log")).read_text().splitlines()[-1],flush=True)
    verify(dest)


if __name__=="__main__":
    if not __debug__:
        raise SystemExit("enable assertions")
    if len(sys.argv)==1:
        build()
    elif len(sys.argv)==3:
        train(*map(Path, sys.argv[1:]))
    elif len(sys.argv)==2:
        verify(Path(sys.argv[1]))
    else:
        raise SystemExit("train.py [teacher-folder] [weight-folder]")

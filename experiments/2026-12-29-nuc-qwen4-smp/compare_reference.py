"""Independent CPU check of every predicted vocabulary vector for audited answers.

Use the pinned llama.cpp host binary, single input position and FP32 K/V.
The only temporary bulk output is removed after hashing each question.
"""
import argparse
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from analyze import read_stage
from bench import match
from channel import VOCAB, EOG, top_two
from fetch import CACHE, DISK
from layout import name, require, REVISION
from measure import REFERENCE, vocab


def render(pred):
    seq = " ".join(str(t[0]) for t in pred)
    return vocab("decode", seq.encode())


def reference(r, binary, out):
    case = r["case"]
    print("CPU reference", case, flush=True)
    stdin = (" ".join(map(str, r["input"])) + "\n").encode()
    pred = []
    digest = hashlib.sha256()
    with tempfile.TemporaryDirectory(dir=out) as tmp:
        scores = Path(tmp)/"predictions.f32"
        with (out/(case+".log")).open("xb") as log:
            proc = subprocess.run([binary, CACHE/name(1), "run-all", str(r["limit"]), scores],
                                  input=stdin, stdout=subprocess.PIPE, stderr=log, check=True)
        lines = proc.stdout.decode("ascii").splitlines()
        require(1 <= len(lines) <= r["limit"], "reference prediction count")
        with scores.open("rb") as src:
            for i,line in enumerate(lines):
                m = re.fullmatch(r"TOKEN (\d+) (\d+) (\d+) ([a-f0-9]{8}) ([a-f0-9]{8})", line)
                require(m and int(m[1])==len(r["input"])-1+i, "reference position")
                row = [int(m[2]),int(m[3]),m[4],m[5]]
                data = src.read(4*VOCAB)
                require(list(top_two(data)) == row, "reference top two")
                if i == 0:
                    first = hashlib.sha256(data).hexdigest()
                digest.update(data)
                pred.append(row)
            require(not src.read(1), "trailing scores")
    eog = pred[-1][0] in EOG
    require((eog or len(pred)==r["limit"]) and all(t[0] not in EOG for t in pred[:-1]),
            "invalid stop position")
    return dict(case=case, revision=REVISION, input=r["input"], limit=r["limit"],
                eog=eog, tokens=pred, sha256=first, logits=digest.hexdigest())


def compare(path, stage, binary, winner, out):
    rows, _ = read_stage(path, stage, winner, raw=True)
    require(DISK.is_mount() and CACHE.stat().st_dev == DISK.stat().st_dev, "Cache missing")
    targets = {}
    for r in rows:
        if r["audit"]:
            targets.setdefault(r["case"],r)
    require(targets,"no audited requests")
    out.mkdir()
    checks={}
    for case,r in targets.items():
        result = reference(r, binary, out)
        checks[case] = dict(reference=result, all_logits=result["logits"] == r["stats"]["logits"],
                            first_logits=result["sha256"]==r["sha256"],
                            all_top_two=result["tokens"]==r["tokens"],
                            same_eog=r["eog"]==result["eog"],
                            same_text=render(result["tokens"])==render(r["tokens"]))
        if case not in ("next","single"):
            checks[case]["text"]=render(r["tokens"]).decode("utf-8", errors="replace")
        (out/"result.json").write_text(json.dumps(checks, indent=2, ensure_ascii=False)+"\n")
        print(case,len(result["tokens"]),"predictions",checks[case]["all_logits"],
              checks[case]["all_top_two"],checks[case]["same_text"],flush=True)
        match(r,result)
        require(checks[case]["all_logits"] and checks[case]["same_text"],
                "llama.cpp vocabulary or text discrepancy")
    print("Q4_REFERENCE_OK",stage,flush=True)


if __name__=="__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("stage", choices=("check","long","confirm"))
    p.add_argument("path",type=Path)
    p.add_argument("out",type=Path)
    p.add_argument("--reference",type=Path,default=REFERENCE)
    p.add_argument("--winner")
    a=p.parse_args()
    compare(a.path,a.stage,a.reference,a.winner,a.out)

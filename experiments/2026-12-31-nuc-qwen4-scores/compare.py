"""Summarize the full first vocabulary, not just the two top scores."""
import array
import hashlib
import json
import math
from pathlib import Path
import sys

def scores(path):
    raw = path.read_bytes()
    assert sys.byteorder == "little" and len(raw) == 248320*4
    arr = array.array("f", raw)
    assert all(map(math.isfinite, arr))
    return arr, hashlib.sha256(raw).hexdigest()

def compare(a,b):
    delta = [abs(x-y) for x,y in zip(a,b,strict=True)]
    return dict(changed=sum(bool(d) for d in delta), maximum=max(delta),
                mean=math.fsum(delta)/len(delta), worst_id=delta.index(max(delta)))

def report(d):
    prior = d.parent/"long4096"
    board, nuc = scores(d/"board.f32")
    ref, mac = scores(prior/"ref-edge/first.f32")
    assert nuc == json.loads((prior/"board/edge.json").read_text())["sha256"]
    assert mac == json.loads((prior/"ref-edge/result.json").read_text())["sha256"]
    result = dict(board=nuc, reference=mac, previous=compare(board, ref))
    for name in ("tie","control","angle","native_angle","route","split"):
        file = d/(name+".f32")
        if not file.exists() or not file.stat().st_size:
            continue
        values, digest = scores(file)
        changes = []
        seen = set()
        for line in (d/(name+".log")).read_text().splitlines():
            fields = line.split()
            if fields[1].startswith("swap-"):
                changes.append(fields)
            if fields[1].startswith("indexer_top_k-"):
                seen.add((int(fields[0]),int(fields[1].split("-")[-1])))
        assert seen == {(i,j) for i in range(2051,4096) for j in range(3,40,4)}
        result[name] = dict(digest=digest, vs_nuc=compare(values,board), vs_mac=compare(values,ref),
                            sets=len(seen), changed_sets=len(changes), first=changes[:10])
    host = d/"host.f32"
    if host.exists() and host.stat().st_size:
        vals, digest = scores(host)
        result["host"] = dict(digest=digest, vs_nuc=compare(vals,board))
    return result

if __name__ == "__main__":
    print(json.dumps(report(Path(sys.argv[1])),indent=2))

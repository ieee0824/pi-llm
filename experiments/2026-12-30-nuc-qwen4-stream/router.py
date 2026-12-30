"""Census of the low bits of the exact weights. Local, read-only and scalar."""
import argparse
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent / "2026-12-29-nuc-qwen-moe"))
from layout import FILES, REVISION, name, load, require


def check(folder):
    _, tensors = load(folder)
    results = []
    for i in range(40):
        part = tensors[f"blk.{i}.ffn_gate_inp.weight"]
        require(part.kind == "F32" and part.shape == (2048,256), "router layout")
        path = folder/name(part.part)
        require(path.stat().st_size == FILES[part.part-1][0], "shard extent")
        with path.open("rb") as src:
            src.seek(part.start)
            buf = src.read(part.size)
        require(len(buf) == 256*2048*4, "missing rows")
        nonzero = []
        for base in range(0,len(buf),part.row):
            data = buf[base:base+part.row]
            low = data[0::4]
            high = data[1::4]
            if not any(low) and not any(high):
                continue
            nonzero.append(sum((a|b) != 0 for a,b in zip(low,high,strict=True)))
        results.append([i,len(nonzero),sum(nonzero)])
    experts = [t for k,t in tensors.items() if k.endswith("_exps.weight")]
    require(len(experts) == 120 and all(t.kind == "Q4_K" and t.shape[2] == 256 for t in experts),
            "unexpected expert matrix")
    return dict(revision=REVISION, elements=40*256*2048,
                affected_rows=sum(x[1] for x in results), affected_elements=sum(x[2] for x in results),
                affected_by_layer=results, expert_bytes=sum(t.size for t in experts))


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("path",type=Path)
    print(json.dumps(check(p.parse_args().path),indent=2))

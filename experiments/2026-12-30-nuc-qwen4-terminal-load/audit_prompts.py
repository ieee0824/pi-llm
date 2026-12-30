"""Full-score and routing checks for the two new interactive prompts."""
import argparse
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/"2026-12-30-nuc-qwen4-steady"))
import stride_model as upstream
from steady_study import l, q8, s, d, terminal, require

CASES = json.loads((HERE/"questions.json").read_text())
BEST = "nt-ar-bc-du16-tvfast"
KEYS = ("counts", "books")


def inputs(known, stage, saved=None):
    require(stage == "audit" and tuple(CASES)==KEYS, "wrong inputs")
    seen = upstream.prior_inputs()
    values = q8.inputs_for(known,KEYS,CASES,saved,limit=128)
    for key in KEYS:
        tokens, limit = values[key]
        require(len(tokens)==94 and limit==128 and tuple(tokens) not in seen, "repeated input")
        seen.add(tuple(tokens))
    return values


def checks():
    for mode in (d.BASE,BEST):
        config = mode,d.METHOD
        yield q8.Trial("prime",config,0,"cold")
        for case in KEYS:
            yield q8.Trial(case,config,0,"hit")


def verify(root, *, live=False, raw=False):
    require(not live or raw, "need raw audit")
    if live:
        require(upstream.incumbent() == BEST, "measured mode changed")
        root.mkdir()
    rows, meta = s.gather(root,"audit",checks(),live,raw,inputs_for=inputs,setup=l.ready)
    peak = max(d.metrics(r)["peak_us"] for r in rows)
    require(0 < peak < 500 and all(r["audit"] for r in rows), "guard or audit")
    refs = {}
    for key in KEYS:
        old,new = [r for r in rows if r["case"] == key]
        require((old["mode"],new["mode"]) == (d.BASE,BEST), "audit pair")
        q8.match(old,new)
        refs[key] = new
    q8.verify_summary(root/"audit",dict(meta=meta,peak_us=peak),live)
    return refs,peak


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__,allow_abbrev=False)
    p.add_argument("root",type=Path)
    p.add_argument("--raw",action="store_true")
    p.add_argument("--run",action="store_true")
    a=p.parse_args()
    refs,peak=verify(a.root,live=a.run,raw=a.raw)
    print("AUDIT_OK",round(peak,3),[(k,len(r["tokens"]),r["eog"])for k,r in refs.items()])

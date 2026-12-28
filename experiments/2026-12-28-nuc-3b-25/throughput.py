"""Compare verified 3B LAN runs. Recompute headline rates from durations."""
from collections import defaultdict
import csv
from decimal import Decimal
from pathlib import Path
import sys


ROOT=Path(__file__).resolve().parent.parent
PREFIX="2026-12-28-nuc-"
BOARDS=("3b-25","width-smt","3b-multistep","attention","swiglu","3b-code","ports-final")
SECTIONS={"controls":"dev","kernels":"dev","policy":"dev","widths":"dev","width-smt":"dev"}


def files(root):
    for name in BOARDS:
        folder=root/(PREFIX+name)
        if name=="3b-multistep" and (folder/"widths").is_dir():
            yield name,"widths",folder/"widths/answers.csv"
        for path in sorted((folder/"board").rglob("answers.csv")):
            stage=path.parent.name
            if stage!="shadow": # deliberate duplication of computation
                yield name,(name if stage=="board" else stage),path


def samples(root):
    references={}
    seen=set()
    for name,stage,path in files(root):
        with path.open() as src:
            for row in csv.DictReader(src):
                q=int(row["task"])
                trial=int(row["trial"])
                n=int(row["n"])-1
                assert row["eos"] in ("True","False") and trial in (1,2)
                eos=int(row["eos"]=="True")
                seconds,total=Decimal(row["decode"]),Decimal(row["total"])
                assert n>0 and total>=seconds>0 and len(bytes.fromhex(row["digest"]))==32
                # The digest includes the complete prompt, every pair of IDs
                # and FP32 scores, output bytes and final stop indication.
                slot=SECTIONS.get(stage,stage),q
                ref=row["digest"],row["inputs"],n,eos
                assert references.setdefault(slot,ref)==ref,(path,slot,"different frame")
                port=row.get("port","zwordpf" if stage=="widths" else None)
                assert port
                kernel=row.get("kernel","pi-block-guide-avx2-pool4")
                assert kernel.endswith(("pool4","pool3"))
                key=(name,stage,kernel[-1],port,row["draft"],row.get("attention","ref"),
                     row.get("swiglu","ref"))
                assert (key,q,trial) not in seen
                seen.add((key,q,trial))
                yield key,q,trial,(n,n-eos,seconds,total)


def totals(items):
    pred,out,seconds,total=map(sum,zip(*items,strict=True))
    return dict(answers=len(items),continued=pred,visible=out,seconds=seconds,
                predictions_per_s=pred/seconds,tokens_per_s=out/seconds,
                full_tokens_per_s=(out+len(items))/total)


def report(root=ROOT):
    single={}
    repeated=defaultdict(list)
    history=defaultdict(list)
    for key,q,t,row in samples(root):
        single[key,q,t]=totals([row])
        repeated[key,q,"both"].append(row)
        if key[1]=="history":
            history[key,"all","both"].append(row)
    assert single and history
    assert all(len(v)==2 for v in repeated.values())
    for rows in history.values():
        record=totals(rows)
        assert (record["answers"],record["continued"],record["visible"])==(24,948,924)
    fields=("study","stage","workers","port","draft","attention","swiglu")
    for kind,group in [("one",single),("paired",{k:totals(v) for k,v in repeated.items()}),
                       ("history",{k:totals(v) for k,v in history.items()})]:
        for metric in ("predictions_per_s","tokens_per_s"):
            winner=max(group,key=lambda k:group[k][metric])
            key,q,t=winner
            data={k:round(v,6) if isinstance(v,Decimal) else v for k,v in group[winner].items()}
            yield dict(scope=kind,metric=metric,runs=len(single),**dict(zip(fields,key,strict=True)),
                       task=q,trial=t,**data)


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    result=list(report())
    writer=csv.DictWriter(sys.stdout,fieldnames=result[0],lineterminator="\n")
    writer.writeheader()
    writer.writerows(result)

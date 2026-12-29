"""Offline audit of complete paired runs. No model, private keys or NUC required."""
import argparse
from itertools import groupby
import json
from pathlib import Path
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from four_board import MODEL, check_head, require
from four_run import MODES, orders, prompts, verify


def startup(path):
    lines = path.read_text().splitlines()
    require(not any(s.startswith(("ERROR", "IGPU STOP")) for s in lines), "startup failed")
    require("LOADED "+MODEL in lines and lines[-2:] == ["> IGPU DETACH","DETACHED"], "startup")
    require([r.split()[2] for r in lines if r.startswith("IGPU OK ")] ==
            ["probe","scan","strip","strip","strip","head"], "qualification")
    require(lines.count("IGPU DISPLAY words=98304 restored=1")==4 and
            lines.count("IGPU MAP bound=96 detached=96 pinned=0 submitted=0 drained=0")==3 and
            lines.count("IGPU MAP bound=96 detached=96 pinned=0 submitted=1 drained=1")==1,
            "GOP or PCI mismatch")
    check_head(lines)
    gpu = []
    for row in lines:
        if row.startswith("IGPU CAL "):
            _,_,index,tsc,stamp = row.split()
            require(index == f"sample={len(gpu)}", row)
            gpu.append(int(stamp.split("=")[1])/int(tsc.split("=")[1]))
    require(len(gpu)==3 and all(0.0063<g<0.0065 for g in gpu), "render calibration")
    return median(gpu)


def read(path, stage, check=False):
    raw = [json.loads(s) for s in path.read_text().splitlines()]
    qs, limit, refs = prompts(stage)
    schedule = [(trial, MODES[s], q) for trial, pair in enumerate(orders(stage,check),1)
                for s in pair for q in qs]
    records, seen_ids, comparisons = [], set(), {}
    known = {tuple(ids) for source in ("coding", "history")
             for _,_,ids in prompts(source)[0]}
    prev = None
    for (trial,mode,(i,_,ids)), d in zip(schedule,raw,strict=True):
        require((d["stage"],d["trial"],d["mode"],d["task"]) == (stage,trial,mode,i),
                "trial order or task")
        require(prev is None or d["serial"]==prev, "nonconsecutive GPU receipts")
        if i == 1:
            old = []
        r, old = verify(d,old,refs.setdefault(i,d["wire"]),ids,limit,d["serial"],mode,d["hz"])
        prev = r["serial"]
        seen_ids.add(tuple(old))
        if stage in ("held", "warm"):
            require(tuple(old) not in known, "reused task")
        same = tuple(r[k] for k in ("digest","n","eos","reuse","hits","proposed","w1","w2","w3","w4"))
        require(comparisons.setdefault(i,same)==same,"non-matching pair")
        require(2.95e9<d["hz"]<3.05e9 and d["hz"]==raw[0]["hz"], "host clock")
        require(r["gpu"] >= sum(r.get(k,0) for k in ("stage","queue","read","join")),
                "overlapping or invalid device intervals")
        require(all(type(d[k]) is int and d[k]>0 for k in ("first_ns","decode_ns","total_ns")),
                "host timing format")
        records.append(dict(**r,trial=trial,mode=mode,task=i))
    require(len(seen_ids)==len(qs), "duplicate input")
    require(len({r.get("groups",1187) for r in records if r["mode"]!="cpu"})==1, "changed split")
    return records


def summary(rows, ratio):
    def total(k):
        return sum(r[k] for r in rows)
    def sec(k):
        return sum(r.get(k,0)/r["ticks_s"] for r in rows)
    def ms(k):
        return 1000*sec(k)/max(1,total("w4"))
    predicted = total("n")-len(rows)
    visible = total("n")-total("eos")
    cont = predicted-total("eos")
    wall = total("decode_s")
    return dict(answers=len(rows), tokens=total("n"), eos=total("eos"), pred=predicted,
                out=cont, seconds=wall, tok_s=cont/wall,
                pred_s=predicted/wall, board_tok_s=cont/sec("board_decode"),
                ttft_median_s=median(r["first_s"] for r in rows), full_s=total("total_s"),
                all_tok_s=visible/total("total_s"), w4=total("w4"),
                w1=total("w1"), w2=total("w2"), w3=total("w3"),
                steps=sum(total(k) for k in ("w1","w2","w3","w4")),
                proposed=total("proposed"), hits=total("hits"), calls=total("calls"),
                checked=total("checked"), cpu_ms=ms("cpu"),
                combined_ms=ms("gpu"), stage_ms=ms("stage"), queue_ms=ms("queue"),
                render_ms=ms("render")/ratio, read_ms=ms("read"), join_ms=ms("join"),
                other_ms=ms("gpu")-ms("stage")-ms("queue")-ms("read")-ms("join"),
                samples=total("samples"), sampled_mhz=total("freq")*50/3/max(1,total("samples")))


def line(name, data):
    print(name, " ".join(f"{k}={v:.6f}" if isinstance(v,float) else f"{k}={v}"
                         for k,v in data.items()))


def paired(rows, ratio):
    pairs = []
    for trial, run in groupby(rows,key=lambda r:r["trial"]):
        run = list(run)
        by_mode = {k:summary([r for r in run if r["mode"]==k], ratio) for k in ("cpu","gpu")}
        a,b = by_mode["cpu"],by_mode["gpu"]
        change=100*(b["tok_s"]/a["tok_s"]-1)
        line(f"pair {trial}",dict(cpu=a["tok_s"],gpu=b["tok_s"],change_pct=change,
                                 cpu_ms=a["cpu_ms"],combined_ms=b["combined_ms"],
                                 cpu_board=a["board_tok_s"],gpu_board=b["board_tok_s"],
                                 queue_ms=b["queue_ms"],join_ms=b["join_ms"],
                                 samples=b["samples"],mhz=b["sampled_mhz"]))
        pairs.append(change)
    a,b = (summary([r for r in rows if r["mode"]==k],ratio) for k in ("cpu","gpu"))
    line("cpu",a)
    line("gpu",b)
    change = 100*(b["tok_s"]/a["tok_s"]-1)
    line("delta",dict(tok_s=b["tok_s"]-a["tok_s"], change_pct=change, low_pct=min(pairs),
                      high_pct=max(pairs), head_pct=100*(b["combined_ms"]/a["cpu_ms"]-1),
                      head_s_saved=(a["cpu_ms"]-b["combined_ms"])*a["w4"]/1000,
                      wall_s_saved=a["seconds"]-b["seconds"]))
    return a,b,pairs


if __name__=="__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("startup",type=Path)
    p.add_argument("observations",type=Path)
    p.add_argument("stage",choices=("coding","history","held"))
    p.add_argument("--check",action="store_true")
    args = p.parse_args()
    ratio = startup(args.startup)
    records = read(args.observations,args.stage,args.check)
    if args.check:
        line("check",summary(records,ratio))
    else:
        paired(records,ratio)

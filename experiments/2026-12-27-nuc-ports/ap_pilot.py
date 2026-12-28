"""Isolated AP-only checks after a BSP AVX2 entry refusal. No pool, BSP or holdout."""
import argparse
import csv
import hashlib
from pathlib import Path
from statistics import median
import sys

import ports_board as b

def roster():
    for i in range(5):
        for size in b.contention.SETS:
            for index in range(len(b.PORTS)):
                yield b.PORTS[(i*4+index)%len(b.PORTS)],size,"solo"


def exercise(root,live):
    if live:
        root.mkdir(parents=True,exist_ok=False)
        with (b.samples.ROOT/b.WEIGHTS).open("rb") as weights:
            assert hashlib.file_digest(weights,"sha256").hexdigest()==b.SHA
    def collect(name,cases):
        cmds=["/topo","/clock"]+["/contend "+" ".join(case) for case in cases]
        return b.save(root/(name+".log"),[],cmds,live)
    def table(name,rows):
        if live:
            with (root/(name+".csv")).open("x") as out:
                csv.writer(out,lineterminator="\n").writerows(rows)
    smt=collect("smt",b.contention.order(False))
    matrix=list(b.contention.table(smt,False))
    table("smt",matrix)
    print("SMT verified",len(matrix)-1,flush=True)
    raw=collect("single",roster())
    times={}
    for (port,size,group),sample in b.contention.parse(raw,False,cases=roster()):
        assert group=="solo"
        times.setdefault((size,port),[]).append(sample[0])
    rows=[("size","port","runs","min","median","max","stock_over_variant")]
    for size in b.contention.SETS:
        for port in b.PORTS:
            ts=times[size,port]
            assert len(ts)==5
            stats=[min(ts),median(ts),max(ts),median(times[size,"stock"])/median(ts)]
            rows.append((size,port,len(ts),*(round(s,6) for s in stats)))
    table("single",rows)
    for row in rows:
        print(*row,flush=True)
    return matrix, rows


def development(root,live):
    # Validate stored AP results before touching the model.
    exercise(root,False)
    state=b.save(root/"status.log",[],["/status"],live)
    first,second,end=list(b.events(state))
    assert first==second and end=="DETACHED"
    if first.startswith("MODEL none "):
        if live:
            with (b.samples.ROOT/b.WEIGHTS).open("rb") as weights:
                assert hashlib.file_digest(weights,"sha256").hexdigest()==b.SHA
        data=b.save(root/"load.log",["--model",b.WEIGHTS,"--kernel",b.UNFUSED],[],live)
        assert list(b.events(data))==["KERNEL "+b.UNFUSED,f"MODEL {b.MODEL} {b.UNFUSED}","DETACHED"]
        assert "LOADED "+b.MODEL in data.splitlines()
    else:
        assert first.startswith("MODEL "+b.MODEL+" ")
    return b.model(root,"dev",live)


if __name__=="__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("folder",type=Path)
    parser.add_argument("--dev",action="store_true")
    parser.add_argument("--live",action="store_true")
    args=parser.parse_args()
    if args.dev:
        import compare
        from contextlib import redirect_stdout
        with redirect_stdout(sys.stderr):
            data=development(args.folder,args.live)
        compare.save(compare.aggregate(data),sys.stdout)
    else:
        exercise(args.folder,args.live)

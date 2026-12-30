"""Measure ordinary terminal requests in four blocks. Does not update the board image."""
import argparse
from contextlib import redirect_stdout, redirect_stderr
import io
import json
import math
from pathlib import Path
import sys
import time

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
from audit_prompts import BEST, KEYS, CASES, q8, terminal, require, verify
from measure import timing

REST = 60
BLOCKS = 4
WIDTH = 6


def schedule():
    yield 0,0,KEYS[0]
    for turn in range(1,BLOCKS+1):
        order = KEYS if turn in (1,4) else KEYS[::-1]
        for slot,key in enumerate(order*(WIDTH//2),1):
            yield turn,slot,key


def check_response(row,ref,expected):
    turn,slot,key = expected
    limit=128 if turn else 1
    require((row["turn"],row["slot"],row["case"]) == expected and row["limit"]==limit,
            "wrong block, question or limit")
    require(row["input"]==ref["input"] and row["tokens"]==ref["tokens"][:limit] and
            row["eog"]==(ref["eog"] and len(ref["tokens"])<=limit),
            "terminal prediction changed")
    require(all(math.isfinite(row[k]) for k in ("start","end","total_s")) and
            row["end"]-row["start"]>=row["total_s"]>0, "client interval")
    values=timing(row)
    require(not turn or values["tps"] is not None, "no continuation")
    return values


def replay(path,row):
    # Re-parse every frame with the same receiver. Timestamps come from
    # measurement only. The replay clock cannot enter the reported values.
    q=q8.Replay(path)
    pages,state,wide=q.hello()
    require(pages==q8.COUNT and wide==1, "missing resident guest")
    level,prefill=terminal.configure(q)
    require((level,prefill)==(2,"mix4"), "unexpected terminal configuration")
    initial=terminal.header_state(q,"ON")
    require(initial and initial[0] and (not row["turn"] or initial[1]), "prefix not ready")
    require(terminal.prompt_groups(q,"mix4") is not None, "prefill mode")
    decoded,_=q.decode(row["input"],row["limit"],False,wide=wide)
    require([list(v) for v in decoded["tokens"]]==row["tokens"] and
            decoded["calls"]==row["calls"] and decoded["eog"]==row["eog"],"wire mismatch")
    skipped=16 if row["turn"] else 0
    require(terminal.header_state(q)==(1,1,skipped,66813952),"wrong prefix hit")
    groups,rest=divmod(len(row["input"])-skipped-1,4)
    require(terminal.prompt_groups(q)==("mix4",rest//2,groups), "wrong batch shape")
    q.state(state)
    q.end()
    modes=[x for x in path.read_text().splitlines() if x.startswith("Q4 MODE ")]
    require(modes and modes[-1]=="Q4 MODE "+BEST+" 4 0", "wrong delivery guest")


def run_one(root,ref,pieces,item,previous,*,cases=CASES):
    turn,slot,key=item
    limit=128 if turn else 1
    wire=io.StringIO()
    rendered,err=io.StringIO(),io.StringIO()
    if slot==1 and previous is not None:
        # A fixed part of the experiment. No waits are added to the CLI.
        time.sleep(max(0,previous+REST-time.monotonic()))
    start=time.monotonic()
    with redirect_stdout(rendered),redirect_stderr(err):
        response=terminal.ask(cases[key][0],limit,pieces,log=wire)
    end=time.monotonic()
    row=dict(response,turn=turn,slot=slot,case=key,start=start,end=end)
    row["tokens"]=[list(v) for v in row["tokens"]]
    data=root/f"block{turn}-{slot}.log"
    with data.open("x") as f:
        f.write(wire.getvalue())
    with (root/"runs.jsonl").open("a") as f:
        print(json.dumps(row,separators=(",",":"),allow_nan=False),file=f)
    check_response(row,ref,item)
    replay(data,row)
    print(turn,slot,key,err.getvalue().strip(),flush=True)
    return end


def validate(root,refs):
    rows=q8.read_rows(root)
    require(len(rows)==1+BLOCKS*WIDTH,"incomplete experiment")
    for i,(r,item) in enumerate(zip(rows,schedule(),strict=True)):
        v=check_response(r,refs[item[-1]],item)
        replay(root/f"block{r['turn']}-{r['slot']}.log",r)
        gap=r["start"]-rows[i-1]["end"] if i else 0
        require(gap>=0 and (gap>=REST)==(r["slot"]==1), "missing or unexpected pause")
        r.update(v,gap=gap)
    return rows[1:]


def measure(root, *, live=False, raw=False):
    require(not live or raw,"raw checks required")
    refs,_=verify(root,raw=raw)
    path=root/"terminal"
    if live:
        path.mkdir()
        pieces=terminal.vocabulary()
        previous=None
        for item in schedule():
            previous=run_one(path,refs[item[-1]],pieces,item,previous)
    return validate(path,refs)


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__,allow_abbrev=False)
    p.add_argument("root",type=Path)
    p.add_argument("--run",action="store_true")
    p.add_argument("--raw",action="store_true")
    args=p.parse_args()
    rows=measure(args.root,live=args.run,raw=args.raw)
    print("TERMINAL_OK",len(rows),sum(len(r["tokens"])for r in rows))

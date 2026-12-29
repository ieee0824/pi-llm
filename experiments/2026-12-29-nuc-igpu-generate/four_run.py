"""Interleaved CPU / four-column GPU passes. Check every response before proceeding."""
import argparse
import hashlib
import json
import math
from pathlib import Path
import re
from statistics import median
import struct
import sys
from time import monotonic_ns

HERE = Path(__file__).resolve().parent
sys.path[:0] = [str(HERE), str(HERE.parent/"2026-12-28-nuc-3b-code")]
from four_board import connect, require
import coding
import cross
import four_tasks_held

PREFIX = ("Return only the requested code. No comments, examples or explanations. Keep it concise. "
          "Check units, boundary conditions and the exact return type.\n")
STATE = "VSTATE 1 0 1 0 231 743 228 2688"
REPLIES = ("STATS", "VSTATS", "PSTATS", "PORTSTATS", "ATTNSTATS", "GLUSTATS", "FOUR STATS")
ORDERS = ("AB", "BA", "BA", "AB")
DIVISIONS = (1187, 1024, 896, 768, 640, 512)
MODES = {"A": "cpu", "B": "gpu", "X": "check"}


def prompts(stage):
    if stage in ("held", "warm"):
        qs = list(coding.questions(four_tasks_held.TASKS))
        require(len(set(qs)) == 8, "duplicate questions")
        return [(i, q, []) for i, q in enumerate(qs, 1)], 192, {}
    questions, limit, _ = cross.prompts(stage)
    previous = coding.HERE/"board"/stage/"1-zswap-3-40-dep-80-70-70-soft-wide.log"
    frames = list(cross.s.b.frames(previous.read_text()))
    require(len(questions) == len(frames), "historical baseline")
    return questions, limit, dict(enumerate(frames, 1))


def keyframe(task, limit):
    return f":@0000000000000001{limit} "+(PREFIX+task).encode().hex()


def score(s):
    require(re.fullmatch("[0-9a-f]{8}", s), s)
    v = struct.unpack(">f", bytes.fromhex(s))[0]
    require(math.isfinite(v), "nonfinite")
    return v


def validate_wire(wire, limit, ids, expected):
    require(wire[0].startswith("INPUT ") and wire[-1] in ("DONE eos", "DONE limit"), "response")
    if expected is not None:
        require(wire == expected, "prediction ID, bytes, score bits, input or stop changed")
    actual = list(map(int, wire[0].split()[1:]))
    require(actual and (not ids or actual == ids), "input IDs")
    n = len(wire)-2
    eos = wire[-1] == "DONE eos"
    require(1 < n <= limit and (eos or n == limit), "wrong length")
    for i, msg in enumerate(wire[1:-1], 1):
        tag, a, b, x, y, out = msg.split()
        require(tag == "TOKEN" and 0 <= int(a) < 151665 and 0 <= int(b) < 151665 and
                a != b and score(x) >= score(y), "top two")
        require((out == "-") == (int(a) in (151643,151645)) == (eos and i == n), "stop")
        if out != "-":
            require(bytes.fromhex(out), "empty output")
    return actual, n, eos


def numbers(msg, name, count):
    label, *values = msg.split()
    require(label == name and len(values) == count and all(v.isdigit() for v in values), msg)
    return list(map(int, values))


def parse_report(msg, mode):
    label, which, *pairs = msg.split()
    require(label == "FOUR" and which == mode and pairs[-1] == "error=none", msg)
    attrs = dict(kv.split("=") for kv in pairs[:-1])
    fields = "serial n first decode w4 cpu gpu calls checked stage queue render read freq samples".split()
    if "groups" in attrs:
        fields += ["groups", "join"]
    require(list(attrs) == fields and len(pairs) == len(fields)+1 and
            all(v.isdigit() for v in attrs.values()), "incomplete FOUR receipt")
    return {k:int(v) for k,v in attrs.items()}


def verify(details, prior, expected, ids, limit, serial, mode, hz):
    w, prefix, replies = (details[k] for k in ("wire", "prefix", "replies"))
    actual, n, eos = validate_wire(w, limit, ids, expected)
    common = 0
    for a,b in zip(prior,actual[:-1]):
        if a != b:
            break
        common += 1
    reused = common if common >= 2 else 0
    require(prefix == f"PREFIX {reused}", "prefix mismatch")
    proposed, hits, jobs, fallback = numbers(replies[0], "STATS",4)
    entered, changed, restored, skipped, rows = numbers(replies[1], "AVX2",5)
    width, ap0, ap1, ap2, bsp, slices, overlap = numbers(replies[2],"POOL",7)
    require(replies[3].startswith("PORTS zswap "), "CPU kernel")
    panels = numbers(replies[3].removeprefix("PORTS "), "zswap",4)
    require(replies[4].startswith("ATTNSTATS soft ") and replies[5].startswith("GLUSTATS wide "), "methods")
    g, keys, saves, compared, bad = numbers(replies[4].removeprefix("ATTNSTATS "),"soft",5)
    glu, glu_saves, cmp2, bad2 = numbers(replies[5].removeprefix("GLUSTATS "),"wide",4)
    f = parse_report(replies[6], mode)
    calls = f["calls"]
    require(f["n"] == n and f["first"] > 0 and f["decode"] > 0 and
            f["serial"] == serial+calls <= 2047, "generation serial")
    removed = calls if mode == "gpu" else 0
    groups = f.get("groups", 1187)
    require(groups in DIVISIONS and groups == details.get("division", 1187), "division")
    partial = calls if groups < 1187 else 0
    suffix = (151936 - groups*128) * partial
    require((f.get("join",0)>0) == (partial>0), "AP join")
    require(f["checked"] == (calls*607744 if mode == "check" else 0), "unchecked logits")
    require(calls == (0 if mode == "cpu" else f["w4"]), "routing")
    require((f["cpu"]>0) == (f["w4"]>0 and mode!="gpu"), "unexpected CPU call")
    require((f["gpu"]>f["queue"]>0 and f["render"]>0 and f["stage"]>0 and f["read"]>0)
            if calls else not any(f[k] for k in ("stage","render","queue","read","gpu","samples","freq")),
            "missing GPU or spurious timing")
    require(not fallback and 0 <= hits <= proposed <= 3*(n-1) and hits < n-1, "draft/fallback")
    require(entered == restored == 3*jobs+slices and changed <= entered and not skipped,
            "vector state")
    require(width == 4 and sum([ap0,ap1,ap2,bsp]) == rows and 0 < overlap <= jobs, "workers")
    inputs = len(actual)
    heads = n-hits
    batches = (inputs-reused+15)//16 + heads-1
    positions = inputs-reused+n-1+proposed-hits
    require(jobs == 144*batches+heads-removed+partial and
            rows == 36*(2560+2048+22016+2048)*batches+151936*(heads-removed)+suffix, "CPU projection count")
    require(g == saves == 72*positions and glu == glu_saves == 36*positions and keys > 0 and
            not any((bad, bad2, compared, cmp2)), "attention/SwiGLU")
    # Only the actual head projections removed from CPU work are added back
    # to recover the same width histogram. Do not count them as CPU jobs.
    panels[-1] += removed*cross.m.audit.HEAD - suffix*8
    shape = dict(inputs=inputs, reuse=reused, n=n, hits=hits, proposed=proposed)
    hist = cross.s.counts(shape, panels, 3, "zswap")
    require(hist["w4"] == f["w4"], "width-4 jobs vs CPU counters")
    digest = hashlib.sha256("\n".join(w).encode("ascii")).hexdigest()
    first, decode, total = (details[k]*1e-9 for k in ("first_ns", "decode_ns", "total_ns"))
    require(total >= first+decode-1e-8 and 0 < first < total < 180 and
            abs(decode-f["decode"]/hz) < 0.05+decode*0.02, "clock disagreement")
    return dict(**shape, **hist, digest=digest, eos=int(eos), first_s=first, decode_s=decode,
                total_s=total, ticks_s=hz, board_first=f["first"], board_decode=f["decode"],
                jobs=jobs, avx=entered, **{k:v for k,v in f.items() if k not in
                 ("n","w4","first","decode")}), actual


def request(b, task, limit):
    start = monotonic_ns()
    b.send(keyframe(task, limit))
    inp = b.read()
    prefix = b.read()
    wire = [inp]
    first = None
    for _ in range(limit+2048):
        row = b.read()
        end = monotonic_ns()
        if row.startswith("PROGRESS "):
            continue
        wire.append(row)
        if row.startswith("TOKEN "):
            if first is None:
                first = end
            last = end
        elif row.startswith("DONE "):
            break
        else:
            raise ValueError(row)
    require(first is not None and row.startswith("DONE "), "no completion")
    # Include the final EOS prediction, as in the original Mac timing.
    return dict(first_ns=first-start, decode_ns=last-first, total_ns=end-start,
                wire=wire, prefix=prefix, replies=[b.ask(q) for q in REPLIES])


def orders(stage, check):
    if check:
        return ("X",)
    if stage == "warm":
        return ORDERS[:2]+ORDERS
    return ORDERS if stage == "held" else ORDERS[:2]


def run(args):
    qs, limit, refs = prompts(args.stage)
    if args.smoke:
        require(args.check and args.stage == "coding", "smoke needs coding check")
        qs = qs[:3]
    root = args.out
    root.mkdir(exist_ok=False, parents=True)
    with (root/"wire.log").open("x") as log, (root/"observations.jsonl").open("x") as data, connect(log) as b:
        require(b.live, "missing four-column device")
        b.config()
        b.ask("VSTATE",STATE)
        hz = median(numbers(b.ask("CLOCK"),"CLOCK",5))*50
        require(2.95e9<hz<3.05e9, "TSC")
        serial = None
        for trial, order in enumerate(orders(args.stage,args.check),1):
            for letter in order:
                mode = MODES[letter]
                division = args.groups if mode != "cpu" else 1187
                response = b.ask("FOUR "+mode.upper()+("" if division == 1187 else f" {division}"))
                match = re.fullmatch(f"FOUR {mode} serial=([0-9]+)", response)
                require(match and (serial is None or serial == int(match[1])), response)
                serial = int(match[1])
                old = []
                records = []
                for i,question,ids in qs:
                    raw = dict(division=division, **request(b,question,limit))
                    print(json.dumps(dict(trial=trial, mode=mode, stage=args.stage, task=i,
                                          serial=serial, hz=hz, **raw), separators=(",",":")),file=data,flush=True)
                    rec,old = verify(raw,old,refs.setdefault(i,raw["wire"]),ids,limit,serial,mode,hz)
                    serial = rec["serial"]
                    records.append(rec)
                    print(args.stage,trial,mode,i,"n",rec["n"],"w4",rec["w4"],"checked",rec["checked"],
                          "cpu/gpu_ms",*(round(rec[k]*1000/hz/max(1,rec["w4"]),4) for k in ("cpu","gpu")),
                          "tok/s",round((rec["n"]-1-rec["eos"])/rec["decode_s"],3), flush=True)
                b.ask("VSTATE",STATE)
                print("PASS",mode,trial,"hits",sum(r["hits"] for r in records),
                      "calls",sum(r["calls"] for r in records),
                      "tok/s",round(sum(r["n"]-1-r["eos"] for r in records) /
                                    sum(r["decode_s"] for r in records),4),flush=True)
        b.ask("FOUR CPU", f"FOUR cpu serial={serial}")
        b.ask("IGPU SESSION", "SESSION id=1 max=24 ready=1")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--live", action="store_true",required=True)
    p.add_argument("--check", action="store_true")
    p.add_argument("--smoke", action="store_true")
    p.add_argument("--groups",type=int,choices=DIVISIONS,default=1187)
    p.add_argument("stage",choices=("coding","history","held","warm"))
    p.add_argument("out",type=Path)
    run(p.parse_args())

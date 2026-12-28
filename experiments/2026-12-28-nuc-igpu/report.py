"""Verify either local preparation logs or the single RAM Linux NUC transcript."""
import argparse
import hashlib
from pathlib import Path
import re
import statistics
import sys

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
sys.path.insert(0, str(ROOT/"nuc/gpu/ram"))
import board

ROWS = 151936
FIRST = (ROWS, 113920, 75968, 37952, 0)
CASES = {int(t): h for t, h, _ in (line.split("\t") for line in
         (ROOT/"nuc/gpu/src/cases.tsv").read_text().splitlines())}
PREFILL = {int(t): h for t, h, _ in (line.split("\t") for line in
           (ROOT/"nuc/gpu/src/prefill.tsv").read_text().splitlines())}
JOINT = {int(t): h for t, h, _ in (line.split("\t") for line in
         (ROOT/"nuc/gpu/src/joint.tsv").read_text().splitlines())}


def require(ok, *at):
    if not ok:
        raise ValueError(at)


def read(path):
    lines = path.read_text().splitlines()
    for line in lines:
        require(not line.startswith(("STOP", "ERROR", "FIRST_MISMATCH", "OFFLOAD_ERROR",
                                     "INVALID_REPLY", "thread '", "panic")), path, line)
    return lines


def fields(s, name):
    require(s.startswith(name+" "), s)
    result = {}
    for pair in s.split()[1:]:
        k, v = pair.split("=")
        require(k not in result and (k=="sha256" or re.fullmatch(r"[0-9]+", v)), s)
        result[k] = v if k=="sha256" else int(v)
    return result


def at(s, name, **expected):
    result = fields(s, name)
    for k, v in expected.items():
        require(result.get(k)==v, s, k, v)
    return result


def apple(lines):
    require(lines[0].startswith('GPU name="Apple M2" vendor=0x1027f00 type=0x4 '), lines[0])


def host(path, replay=True):
    for name in ("check", "check2"):
        previous = (path / f"apple-{name}.log").read_text().splitlines()
        apple(previous)
        require(previous[-1].startswith("STOP output bounds"), name)
    passed = read(path / "apple-check3.log")
    apple(passed)
    require(len(passed)==14 and passed[-1]=="PROBE_OK launches=12 checked=3020 rejected=5", "probe")
    i = 1
    for width in range(1,5):
        for first, n in ((0,160),(7,141),(159,1)):
            row = at(passed[i],"PROBE",width=width,first=first,rows=n,checked=width*n)
            require(row["gpu_ns"]>0, i)
            i += 1
    for case, task in (("dev",1), ("reserve",8)):
        lines = read(path / f"apple-{case}.log")
        apple(lines)
        require(len(lines)==7, case)
        at(lines[1],"RESIDENT",bytes=194478080)
        for w in range(1,5):
            row = at(lines[w+1],"HEAD",task=task,width=w,rows=ROWS,checked=ROWS*w)
            require(min(row["gpu_ns"],row["wall_ns"])>0, w)
        at(lines[-1],"HEAD_OK",task=task,launches=4,checked=10*ROWS,top2_bits=10)
    mixed = read(path / "apple-split.log")
    apple(mixed)
    require(len(mixed)==18, len(mixed))
    for i, line in enumerate(mixed[1:-1]):
        w, q = 1+i//4, 1+i%4
        row = at(line,"SPLIT",width=w,q=q,first=FIRST[q],checked=ROWS*w)
        require(row["gpu_ns"]>0, line)
    at(mixed[-1],"SPLIT_OK",task=1,launches=16,checked=40*ROWS,top2_bits=40)
    print("HOST_OK", "M2", "probe=3020 head=3038720 split=6077440")
    for version in (1,2):
        probe=read(path/f"apple-byte{version}-check.log")
        head=read(path/f"apple-byte{version}-dev.log")
        for rows in (probe,head):
            apple(rows)
            require(rows[1]=="ALGORITHM byte-reconstruction","not byte validation")
        require(len(probe)==15 and len(head)==8,version)
        for expected,got in zip(passed[1:-1],probe[2:-1]):
            require(expected.split(" gpu_ns=")[0]==got.split(" gpu_ns=")[0],expected,got)
            require(fields(got,"PROBE")["gpu_ns"]>0,got)
        require(probe[-1]==passed[-1],version)
        at(head[2],"RESIDENT",bytes=194478080)
        for w in range(1,5):
            item=at(head[w+2],"HEAD",task=1,width=w,rows=ROWS,checked=ROWS*w)
            require(min(item["gpu_ns"],item["wall_ns"])>0,w)
        at(head[-1],"HEAD_OK",task=1,launches=4,checked=10*ROWS,top2_bits=10)
    print("HOST_BYTE_OK","M2","probe=3020 head=1519360 per version")
    if replay:
        lines = read(path / "apple-replay.log")
        apple(lines)
        content = [s for s in lines if s.startswith(("INPUT ","TOKEN "))]
        require(len(content)==17 and content[0].startswith("INPUT "), "token count")
        digest = hashlib.sha256(("\n".join(content)+"\n").encode()).hexdigest()
        require(digest==CASES[1] and lines[-3]=="DONE limit" and lines[-1]=="REPLAY_OK", digest)
        at(lines[-2],"FULL",task=1,q=4,trial=0,tokens=16,calls=16,checked=16*ROWS,
           outputs=16*ROWS,sha256=digest)
        print("REPLAY_OK",digest,"rows=2430976")
        lines = read(path / "apple-prefill.log")
        apple(lines)
        require(lines[1]=="ALGORITHM gate16" and lines[-1]=="PREFILL_OK","prefill")
        upload = at(lines[2],"GATES_RESIDENT",layers=36,bytes=507248640)
        require(upload["setup_us"]>0 and lines[-3]=="DONE limit","gate upload / stop")
        content = [s for s in lines if s.startswith(("INPUT ","TOKEN "))]
        require(len(content)==2 and content[0].startswith("INPUT ") and
                len(content[0].split())==151 and content[1].startswith("TOKEN "),"gate transcript")
        digest = hashlib.sha256(("\n".join(content)+"\n").encode()).hexdigest()
        require(digest==PREFILL[1],"gate prediction")
        gate_row(lines[-2],1,0,1)
        print("PREFILL_OK",digest,"calls=324 checked=57065472")
        lines = read(path/"apple-joint.log")
        apple(lines)
        require(lines[1:4]==["ALGORITHM byte-reconstruction",lines[0],"ALGORITHM gate16"],
                "joint device/algorithm")
        at(lines[4],"GATES_RESIDENT",layers=36,bytes=507248640)
        content = [s for s in lines if s.startswith(("INPUT ","TOKEN "))]
        digest = hashlib.sha256(("\n".join(content)+"\n").encode()).hexdigest()
        require(digest==CASES[1] and lines[-3]=="DONE limit" and lines[-1]=="JOINT_OK",
                "joint prediction",digest)
        both = joint_row(lines[-2],1,0,3,4)
        require(both["calls"]==16 and both["outputs"]==16*ROWS and
                both["proposed"]==both["accepted"]==0,"joint Mac counts")
        print("JOINT_OK",digest,"checked",both["checked"]+both["gate_checked"])


def micro(iterator, task):
    sums = [0]*5
    for w in range(1,5):
        ns = [[] for _ in FIRST]
        for trial in range(6):
            for i in range(5):
                q = (i+trial)%5
                row = at(next(iterator),"MICRO",task=task,width=w,trial=trial,q=q,cpu=FIRST[q],
                         gpu=ROWS-FIRST[q],checked=w*ROWS)
                require(row["wall_ns"]>0 and (row["gpu_ns"]>0)==bool(q),row)
                if trial:
                    ns[q].append(row["wall_ns"])
        for q, runs in enumerate(ns):
            mid = statistics.median(runs)
            sums[q] += mid
            at(next(iterator),"RANGE",task=task,width=w,q=q,min_ns=min(runs),
               median_ns=mid,max_ns=max(runs))
            print(f"task {task} width {w} q {q} ms {min(runs)/1e6:.3f} / {mid/1e6:.3f} / {max(runs)/1e6:.3f}")
    return sums


def validate_head(row,arm,trial):
    if arm:
        require(0<row["calls"]<=16 and row["outputs"]%ROWS==0 and
                16*ROWS<=row["outputs"]<=4*ROWS*row["calls"],row)
    else:
        require(row["calls"]==row["outputs"]==0,row)
    require(row["checked"]==(row["outputs"] if trial==0 else 0),row)


def full(iterator, q):
    for task in (1,8):
        measured = {0:[],q:[]}
        proposals = None
        for trial in range(4):
            for arm in ((q,0) if trial==2 else (0,q)):
                row = at(next(iterator),"FULL",task=task,trial=trial,q=arm,tokens=16,sha256=CASES[task])
                require(row["entries"]==row["restored"]>0 and row["overlap"]>0, row)
                require(min(row["ttft_ns"], row["next_ns"])>0, row)
                pair = row["proposed"],row["accepted"]
                if proposals is None:
                    proposals = pair
                require(pair==proposals and pair[0]>=pair[1], row)
                validate_head(row,arm,trial)
                if trial:
                    measured[arm].append((row["ttft_ns"],row["next_ns"]))
        for arm, values in measured.items():
            first = [x/1e6 for x,_ in values]
            speed = [15e9/y for _,y in values]
            print(f"task {task} q {arm} TTFT median {statistics.median(first):.1f} ms "
                  f"next 15 predictions/s {min(speed):.3f} / {statistics.median(speed):.3f} / {max(speed):.3f}")


def paired(stream, q, expected):
    require(next(stream)=="PRIMARY_OK","incomplete primary run")
    device = next(stream)
    require(device==expected,"dot device changed",device)
    require(next(stream)=="ALGORITHM integer-dot","wrong extension")
    next_row = next(stream)
    if next_row.startswith("DOT_UNAVAILABLE build:"):
        print("H3 unavailable",next_row)
        return False
    probe = ["PILLM-GPU/1 NUC","FIXTURES_OK bytes=65680","PCI 0000:00:02.0 8086:9a78 i915 renderD128",
             device,next_row]+[next(stream) for _ in range(12)]+[f"SEND_MODEL bytes={board.LENGTH}"]
    require(board.probe_complete(probe),"extra probe incomplete")
    ratios = []
    for task in (1,8):
        totals = {share:[0,0] for share in sorted({q,4})}
        for w in range(1,5):
            for share, sums in totals.items():
                ns = [[],[]]
                for trial in range(6):
                    for arm in (trial%2,1-trial%2):
                        t = at(next(stream),"DOT",task=task,width=w,q=share,trial=trial,arm=arm,checked=ROWS*w)
                        require(t["gpu_ns"]>0 and t["wall_ns"]>0,t)
                        if trial:
                            ns[arm].append(t["wall_ns"])
                for arm, runs in enumerate(ns):
                    mid = statistics.median(runs)
                    sums[arm] += mid
                    print(f"paired task {task} q {share} width {w} arm {arm} ms "
                          f"{min(runs)/1e6:.3f} / {mid/1e6:.3f} / {max(runs)/1e6:.3f}")
        for share, (base, dot) in totals.items():
            if share==4:
                ratios.append(dot/base)
            print(f"paired task {task} q {share} dot/base {dot/base:.4f}")
    require(next(stream)=="DOT_OK","extra incomplete")
    verdict = "supported" if max(ratios)<1 else "contradicted" if min(ratios)>1 else "inconclusive"
    print("H3",verdict)
    return True


def gate_row(line, task, trial, gpu):
    inputs = {1:150,2:128,7:157}[task]
    calls = gpu*(inputs//16)*36
    values = calls*16*11008 if trial==0 else 0
    row = at(line,"PREFILL",task=task,trial=trial,gpu=gpu,inputs=inputs,calls=calls,
             checked=values,sha256=PREFILL[task])
    require(row["ttft_ns"]>0,row)
    return row["ttft_ns"]


def gates(stream, device):
    item = next(stream)
    require(item==device and next(stream)=="ALGORITHM gate16","gate device or algorithm")
    line = next(stream)
    if line.startswith("GATES_UNAVAILABLE build:"):
        print("H4 unavailable",line)
        return False
    else:
        meta = at(line,"GATES_RESIDENT",layers=36,bytes=507248640)
        print("gate setup_us",meta["setup_us"])
        ratios = []
        for task in (2,7):
            ns = [[],[]]
            for trial in range(4):
                for arm in ((1,0) if trial==2 else (0,1)):
                    t = gate_row(next(stream),task,trial,arm)
                    if trial:
                        ns[arm].append(t)
            for arm, times in enumerate(ns):
                print(f"prefill task {task} gpu {arm} ms "
                      f"{min(times)/1e6:.3f} / {statistics.median(times)/1e6:.3f} / {max(times)/1e6:.3f}")
            ratios.append(statistics.median(ns[1])/statistics.median(ns[0]))
            print(f"prefill task {task} gate/CPU {ratios[-1]:.4f}")
        require(next(stream)=="PREFILL_OK","incomplete gate run")
        verdict = "supported" if max(ratios)<=.97 else "contradicted" if min(ratios)>=1 else "inconclusive"
        print("H4",verdict)
    return True


def joint_row(line,task,trial,arm,q):
    inputs = {1:150,3:154,6:125}[task]
    gates = inputs//16*36 if arm&2 else 0
    row = at(line,"JOINT",task=task,trial=trial,arm=arm,q=q if arm&1 else 0,
             inputs=inputs,tokens=16,gate_calls=gates,gate_checked=gates*16*11008 if not trial else 0,
             sha256=CASES[task] if task==1 else JOINT[task])
    validate_head(row,arm&1,trial)
    require(min(row["ttft_ns"],row["next_ns"])>0,row)
    return row


def interval(vals):
    return f"{min(vals):.3f} / {statistics.median(vals):.3f} / {max(vals):.3f}"


def joint(stream,q,available):
    if not available:
        require(next(stream)=="JOINT_UNAVAILABLE","unexpected combined measurement")
        print("joint unavailable")
        return
    ratios = []
    for task in (3,6):
        attempts = None
        counts = None
        times = [[] for _ in range(4)]
        for trial in range(5):
            for offset in range(4):
                arm = (offset+max(0,trial-1))%4
                item = joint_row(next(stream),task,trial,arm,q)
                require(item["entries"]==item["restored"]>0 and item["overlap"]>0,item)
                pair = item["proposed"],item["accepted"]
                if attempts is None:
                    attempts = pair
                require(pair==attempts and pair[0]>=pair[1],item)
                if arm&1:
                    seen = item["calls"],item["outputs"]
                    if counts is None:
                        counts = seen
                    require(seen==counts,item)
                if trial:
                    times[arm].append((item["ttft_ns"],item["next_ns"]))
        medians = []
        for arm, values in enumerate(times):
            totals = [x+y for x,y in values]
            medians.append(statistics.median(totals))
            print(f"joint task {task} arm {arm} "
                  f"sum ms {interval([t/1e6 for t in totals])} "
                  f"TTFT ms {interval([x/1e6 for x,_ in values])} "
                  f"next 15 predictions/s {interval([15e9/y for _,y in values])}")
        ratios.append(medians[3]/medians[0])
        print(f"joint task {task} both/CPU {ratios[-1]:.4f} "
              f"both/head {medians[3]/medians[1]:.4f} both/gate {medians[3]/medians[2]:.4f}")
    require(next(stream)=="JOINT_OK","incomplete combined measurements")
    verdict = "supported" if max(ratios)<=.97 else "contradicted" if min(ratios)>=1 else "inconclusive"
    print("joint",verdict)


def hardware(lines):
    end = lines.index(f"SEND_MODEL bytes={board.LENGTH}") + 1
    require(board.probe_complete(lines[:end]),"Intel probe")
    stream = iter(lines[end:])
    require(next(stream)==f"MODEL_OK bytes={board.LENGTH} sha256={board.MODEL}","wrong model")
    at(next(stream),"PACK_OK",bytes=board.LENGTH)
    upload = at(next(stream),"RESIDENT",bytes=194478080)
    print("upload_us",upload["upload_us"])
    a = micro(stream,1)
    q = min(range(1,5),key=lambda k:a[k])
    at(next(stream),"LOCK",q=q,cpu_ns=a[0],selected_ns=a[q])
    b = micro(stream,8)
    at(next(stream),"CONFIRM",q=q,cpu_ns=b[0],selected_ns=b[q])
    require(next(stream)=="SETTINGS zswap pool4 soft wide 3 40 dep-80-70-70","wrong settings")
    full(stream,q)
    dot = paired(stream,q,lines[3])
    if lines[0]==board.HELLO[1]:
        gate = gates(stream,lines[3])
        joint(stream,q,dot and gate)
    elif "ALGORITHM gate16" in lines:
        gates(stream,lines[3])
    require(list(stream)==["LAB_OK"],"missing completion or trailing data")
    print(f"NUC_OK q={q} micro time vs CPU dev={a[q]/a[0]:.4f} reserve={b[q]/b[0]:.4f}")
    if all(x[q]*100<=97*x[0] for x in (a,b)):
        print("H2 supported")
    elif all(x[0]<=min(x[1:]) for x in (a,b)):
        print("H2 contradicted")
    else:
        print("H2 inconclusive")


if __name__=="__main__":
    p = argparse.ArgumentParser(description=__doc__)
    group = p.add_mutually_exclusive_group(required=True)
    group.add_argument("--host", action="store_true")
    group.add_argument("--board",type=Path)
    args=p.parse_args()
    if args.host:
        host(HERE/"host")
    else:
        hardware(read(args.board))

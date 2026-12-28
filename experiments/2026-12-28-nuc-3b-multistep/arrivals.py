"""Timestamp CLI replies without changing client or firmware timing endpoints."""
import csv
from pathlib import Path
from statistics import median
import subprocess
import tempfile
from time import perf_counter_ns


def capture(exe, path, opts, commands):
    # Avoid a pipe cycle when sending multiple Unicode prompts. Prefixes
    # and input IDs remain the same as the original comparison protocol.
    cmd = [str(exe), "nuc", "listen", "--ram", "--addr", "10.0.2.100:24041",
           "--peer", "10.0.2.15", "--timeout", "12m", "--trace", *opts]
    path.parent.mkdir(exist_ok=True,parents=True)
    trace = path.with_suffix(".trace")
    stamps = path.with_suffix(".times")
    print("waiting for NUC",path.stem,flush=True)
    records = []
    with tempfile.TemporaryFile() as inp, trace.open("xb") as out:
        inp.write(("\n".join([*commands,"/detach"])+"\n").encode())
        inp.seek(0)
        with subprocess.Popen(cmd,stdin=inp,stdout=subprocess.DEVNULL,stderr=subprocess.PIPE) as proc:
            for raw in proc.stderr:
                now = perf_counter_ns()
                line = raw.removeprefix(b"> ")
                if line.startswith(b"INPUT "):
                    records.append([])
                elif line.startswith(b"TOKEN "):
                    records[-1].append(now)
                out.write(raw)
            result = proc.wait()
    with stamps.open("x") as f:
        for ts in records:
            f.write(" ".join(str(t-ts[0]) for t in ts)+"\n")
    if result:
        raise subprocess.CalledProcessError(result,cmd)
    with path.open("xb") as out:
        for line in trace.read_bytes().splitlines(keepends=True):
            if not line.startswith(b"PROGRESS "):
                out.write(line)


def copy(ids, room):
    # Literal reproduction of nuc/src/lookahead.rs on a committed prefix.
    if room == 0 or len(ids)<3:
        return []
    last = len(ids)-1
    best = start = 0
    ambiguous = False
    for j in range(last-1,0,-1):
        if ids[j] != ids[last] or ids[j-1] != ids[last-1]:
            continue
        n=2
        while n<=j and n<16 and ids[j-n] == ids[last-n]:
            n+=1
        if n>best:
            best, start, ambiguous = n, j+1, False
            if n == 16:
                break
        elif n == best and ids[start] != ids[j+1]:
            ambiguous=True
    if best<2 or best==2 and ambiguous:
        return []
    count = min(room, {2:1,3:3}.get(best,room))
    out = []
    for token in ids[start:start+count]:
        if token>=151643:
            break
        out.append(token)
    return out


def bursts(prompt, seq, depth, limit):
    i = 0
    tokens = [c.token for c in seq]
    while i < len(tokens)-1:
        room = min(depth,limit-i-2)
        assert room>=0
        guesses = copy(prompt+tokens[:i+1],room)
        if not guesses and room and seq[i].high>=80:
            guesses = [seq[i].head]
        # Verification starts here. Do not inspect a successor to draft it.
        start = i
        i += 1
        for guess in guesses:
            if guess!=tokens[i]:
                break
            i += 1
        yield start, i, len(guesses)+1


def groups(prompts, seqs, answers, times, limit):
    stamps = [list(map(int,r.split())) for r in times.read_text().splitlines()]
    for r, ts in zip(answers, stamps, strict=True):
        q = r["task"]
        depth = 0 if r["draft"].endswith(":single") else int(r["draft"].split(":")[0])
        assert len(ts) == r["n"] == len(seqs[q])
        assert ts[0] == 0 and all(a<b for a,b in zip(ts,ts[1:]))
        counts = [0]*4
        adopted = 0
        for i, stop, width in bursts(prompts[q],seqs[q],depth,limit):
            counts[width-1] += 1
            adopted += stop-i-1
            yield dict(trial=r["trial"], draft=r["draft"], task=q, start=i, end=stop,
                       width=width, hits=stop-i-1, elapsed_ns=ts[stop]-ts[i],
                       first_ns=ts[i+1]-ts[i])
        assert adopted == r["hits"]
        assert counts == [r[f"w{k}"] for k in (1,2,3,4)]
        r["arrivals_s"] = round(ts[-1]/1e9,9)
        r["drift_ms"] = round((r["arrivals_s"]-r["decode"])*1000,6)


def stats(events):
    for trial in (1,2,0):
        for w in (1,2,3,4):
            group=[r for r in events if r["width"] == w and (not trial or r["trial"]==trial)]
            ns=[r["elapsed_ns"] for r in group]
            gap=[r["elapsed_ns"]-r["first_ns"] for r in group]
            yield dict(trial=trial or "all",width=w,count=len(ns),min_ms=min(ns)/1e6,
                       median_ms=median(ns)/1e6,max_ms=max(ns)/1e6,mean_ms=round(sum(ns)/len(ns)/1e6,6),
                       adopted=sum(r["hits"] for r in group),max_gap_ms=max(gap)/1e6,
                       seconds=round(sum(ns)/1e9,9))

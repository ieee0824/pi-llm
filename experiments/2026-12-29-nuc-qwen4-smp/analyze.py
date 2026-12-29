"""Check saved Q4 results against the wire and previous image, without the NUC."""
import argparse
from collections import defaultdict
import json
import math
from pathlib import Path
import statistics
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from bench import clear_template, STAGES, HELD, UNSEEN, originals, match, schedule, questions, validate_stats
from probes import clock, hello, stats, probe, LENGTHS
from channel import Channel, COUNT, EOG, VOCAB, as_float, valid_question
from layout import require, REVISION
from measure import timing, verify
from report import spread, receipt

TICKS = ("q4", "q8", "bf16", "f32", "grouped", "gdn", "attention", "other")
METRICS = ("first_s", "tps", "predictions_per_s", "total_s", "full_tps")
PAIRS = (("base-1", "rows-2"), ("base-1", "rows-4"), ("rows-2", "rows-4"),
         ("rows-4", "cached-4"), ("cached-4", "dense-4"), ("dense-4", "swap-4"),
         ("swap-4", "gdn-4"), ("gdn-4", "kv-4"), ("kv-4", "quant-4"),
         ("quant-4", "experts-4"), ("base-1", "experts-4"), ("base-1", "experts-1"),
         ("experts-1", "experts-2"), ("experts-1", "experts-4"),
         ("experts-2", "experts-4"), ("no-kv-4", "experts-4"), ("no-gdn-4", "experts-4"),
         ("experts-4","p8-4"), ("experts-4","p16-4"), ("experts-4","pall-4"),
         ("p8-4","pall-4"), ("p16-4","pall-4"), ("pall-4","prows-4"), ("quant-4","prows-4"),
         ("experts-4","hc-4"), ("experts-4","silu-4"), ("experts-4","gates-4"),
         ("silu-4","gates-4"), ("hc-4","gates-4"), ("gates-4","fast-4"),
         ("experts-4","fast-4"), ("pall-4","pgates-4"), ("pgates-4","pfast-4"),
         ("pall-4","pfast-4"), ("fast-4","p8fast-4"), ("fast-4","p16fast-4"),
         ("fast-4","pfast-4"), ("p8fast-4","pfast-4"), ("p16fast-4","pfast-4"),
         ("pfast-4","rfast-4"))


class Replay(Channel):
    def __init__(self, file):
        self.lines = iter(file.read_text().splitlines())

    def line(self, expected=None, *, record=True):
        text = next(self.lines, None)
        require(text is not None and (expected is None or text == expected),
                f"unexpected line {str(text)[:110]}, expected {str(expected)[:110]}")
        return text

    def send(self, command):
        self.line("> " + command)

    def end(self):
        self.ask("DETACH", "DETACHED")
        require(next(self.lines, None) is None, "extra frames")


def probe_summary(path):
    saved = json.loads((path / "probes.json").read_text())
    link = Replay(path / "wire.log")
    initial = hello(link, 0)
    hz = clock(link)
    require(hz == saved["hz"], "probe clock")
    samples = defaultdict(list)
    boundary = []
    if saved["rows"][0]["task"] == "pages":
        link.ask("Q4 SMP", "Q4 SMP 2")
    for row in saved["rows"]:
        value = probe(link, row["mode"], row["width"], row["task"])
        require(value == {k:v for k,v in row.items() if k != "iteration"}, "probe transcript")
        if row.get("iteration", 0) > 0:
            key = (row["task"], row["mode"], row["width"])
            samples[key].append(row["value"] * 1e6 / hz)
        elif "iteration" not in row and row["task"] not in ("rows", "pages", "activation"):
            boundary.append(row["task"])
    require(link.status() == (0, 1, 1), "unexpected upload")
    final = link.memory(0)
    link.end()
    require(boundary == [15,16,17,31,32,33,63,64,65,127,128,129,2047], "boundary coverage")
    require(len(samples) == len(LENGTHS)*4+1 and all(len(v)==5 for v in samples.values()),
            "probe repetitions")
    return dict(hz=hz, before=initial, after=final, boundary=boundary, us={
        f"{n}-{m}-{w}": spread(v) for (n,m,w),v in sorted(samples.items())})


def check_answer(r):
    ids, limit, pred = r["input"], r["limit"], r["tokens"]
    valid_question(ids, limit)
    require(len(pred) == len(r["received_s"]) and 1 <= len(pred) <= limit, "missing steps")
    require(r["eog"] == (pred[-1][0] in EOG) and (r["eog"] or len(pred) == limit),
            "unexpected stop")
    require(not any(p[0] in EOG for p in pred[:-1]), "early stop")
    require(r["revision"] == REVISION and r["backend"] == "nuc", "model or target")
    require(len(bytes.fromhex(r["sha256"])) == 32, "first score SHA-256")
    require(all(r[k] == value for k,value in timing(r).items()), "incorrect timing")
    for a,b,x,y in pred:
        u,v = as_float(x), as_float(y)
        require(math.isfinite(u) and math.isfinite(v) and 0 <= min(a,b) < max(a,b) < VOCAB
                and (u > v or u == v and a < b), "invalid top two")
    validate_stats(r)


def replay_one(link, r, *, prefill=None):
    name, width, audit = r["mode"], r["width"], r["audit"]
    mode = f"Q4 MODE {name} {width} {int(audit)}"
    link.ask(mode, mode)
    link.ask("Q4 MODE", mode)
    if prefill is not None:
        link.ask(f"Q4 PREFILL {prefill}", f"Q4 PREFILL {prefill} 0 0")
    n, limit, pred = len(r["input"]), r["limit"], r["tokens"]
    cmd = f"Q4 ASK {limit} 1 " + " ".join(map(str, r["input"]))
    link.ask(cmd, f"Q4 START {n} {limit}")
    for i in range(n-1):
        link.line(f"Q4 INPUT {i}")
    for i,(a,b,x,y) in enumerate(pred, n-1):
        link.line(f"Q4 TOKEN {i} {a} {b} {x} {y}")
    link.line(f"Q4 END {len(pred)} {int(r['eog'])} {r['calls']}")
    # Scores are checked at collection. --raw also rechecks local f32 files.
    link.line("Q4 DONE")
    link.state()
    require(link.status() == (COUNT, 1, 1), "unexpected status")
    response = link.ask("Q4 LAST")
    prefix = f"Q4 LAST {name} {width} "
    require(response.startswith(prefix) and stats(response[len(prefix):], width, audit) == r["stats"],
            "stats disagree with guest")
    require(link.memory(COUNT) == r["memory"] and r["memory"]["runtime"], "memory mismatch")


def read_stage(path, stage, winner=None, raw=False):
    runs = [json.loads(line) for line in (path / "runs.jsonl").read_text().splitlines()]
    known = originals()
    queries = questions(stage, known) if stage not in HELD or raw else None
    link = Replay(path / "wire.log")
    start = hello(link, COUNT)
    # Historical images/logs through SMP 2 predate the prefix command.
    if "> Q4 PREFIX CLEAR" in (path / "wire.log").read_text().splitlines():
        clear_template(link)
    hz = clock(link)
    first = {}
    for r, spec in zip(runs, schedule(stage, winner), strict=True):
        case = r["case"]
        require((case, r["mode"], r["width"], r["audit"], r["iteration"]) == spec, "schedule")
        require(r["hz"] == hz, "clock changed")
        if queries is not None:
            require((r["input"], r["limit"]) == queries[case], "unpaired prompt")
        else:
            require(r["limit"] == UNSEEN[case][1], "held-out limit")
        check_answer(r)
        replay_one(link, r)
        if case in known:
            match(r, known[case])
        if case not in first:
            first[case] = r
            if raw:
                verify(r, (path / (case + ".f32")).read_bytes())
        else:
            match(r, first[case])
    if stage in HELD:
        cmd = f"Q4 MODE {winner} 4 0"
        link.ask(cmd, cmd)
        link.ask("Q4 MODE", cmd)
    link.state()
    end = link.memory(COUNT)
    link.end()
    return runs, dict(n=len(runs), hz=hz, before=start, after=end,
                      detailed=sum(r["audit"] for r in runs),
                      predictions=sum(len(r["tokens"]) for r in runs),
                      audited_predictions=sum(len(r["tokens"]) for r in runs if r["audit"]),
                      audited_positions=sum(len(r["tokens"])+len(r["input"])-1
                                            for r in runs if r["audit"]))


def name(r):
    return f"{r['mode']}-{r['width']}"


def profile(r):
    s = r["stats"]
    count = len(r["input"]) + len(r["tokens"]) - 1
    v = s["ticks"] + [s["total"] - sum(s["ticks"])]
    return {k:x * 1000 / (r["hz"] * count) for k,x in zip(TICKS, v, strict=True)}


def pair(a, b):
    require([r["iteration"] for r in a] == [r["iteration"] for r in b] and len(a) >= 3,
            "unpaired rounds")
    out = {}
    for k in METRICS:
        if any(r[k] is None or r[k] <= 0 for r in a+b):
            continue
        seconds = k in ("first_s", "total_s")
        scale = -100 if seconds else 100
        change = [(y[k]/x[k]-1)*scale for x,y in zip(a,b,strict=True)]
        ma, mb = (statistics.median(r[k] for r in runs) for runs in (a,b))
        out[k] = dict(improvements=change, wins=sum(v>0 for v in change),
                      ratio=ma/mb if seconds else mb/ma, improvement_pct=(mb/ma-1)*scale)
    return out


def summarize(runs):
    cases = sorted({r["case"] for r in runs if not r["audit"]})
    if len(cases) > 1:
        # Never combine timing across different prompt lengths.
        return dict(by_case={c: summarize([r for r in runs if r["case"] == c]) for c in cases})
    grouped = defaultdict(list)
    for r in runs:
        if not r["audit"]:
            grouped[name(r)].append(r)
    by_mode = {}
    for plan, rows in grouped.items():
        p = [profile(x) for x in rows]
        by_mode[plan] = dict(
            timing={k:spread([r[k] for r in rows]) for k in METRICS},
            profile_ms_per_position={k:spread([x[k] for x in p]) for k in TICKS},
            cpu_ms_per_position=spread([sum(x.values()) for x in p]),
            jobs=spread([r["stats"]["jobs"] for r in rows]),
            calls=spread([r["calls"] for r in rows]),
            lane_work=rows[0]["stats"]["work"], lane_guards=rows[0]["stats"]["entered"])
    comparisons = {f"{a}/{b}":pair(grouped[a], grouped[b]) for a,b in PAIRS
                   if a in grouped and b in grouped}
    for k in by_mode:
        if k.endswith("-4"):
            if "base-1" in grouped and f"base-1/{k}" not in comparisons:
                comparisons[f"base-1/{k}"] = pair(grouped["base-1"], grouped[k])
            for a,b in ((k[:-1]+"1",k[:-1]+"2"),(k[:-1]+"2",k),(k[:-1]+"1",k)):
                if a in grouped and b in grouped and f"{a}/{b}" not in comparisons:
                    comparisons[f"{a}/{b}"]=pair(grouped[a],grouped[b])
    return dict(by_mode=by_mode, comparisons=comparisons)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("stage", choices=STAGES + ("probes", "transfer"))
    p.add_argument("path", type=Path)
    p.add_argument("--winner")
    p.add_argument("--raw", action="store_true", help="also verify build-only f32 files")
    a = p.parse_args()
    if a.stage == "probes":
        output = probe_summary(a.path)
    elif a.stage == "transfer":
        output = receipt([a.path])
    else:
        runs, output = read_stage(a.path, a.stage, a.winner, a.raw)
        output.update(summarize(runs))
    print(json.dumps(output, indent=2, allow_nan=False))


if __name__ == "__main__":
    main()

"""Serialize experiment commands or check captured EFI and timing records."""
import argparse
from collections import Counter
from dataclasses import dataclass
import hashlib
import json
import math
from pathlib import Path
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
PREV = HERE.parent / "2026-12-27-nuc-coder-15"
sys.path.insert(0, str(PREV))
from quality import common, PREFIXES, verify, self_test
from replay import MODELS, score
import confirmation
import fresh

DEV = [("dev", "plain", 1), ("dev", "B", 1)]
PAIR = [("fresh", "B", 1), ("fresh", "B", 2)]
RUNS = {
    "large": DEV + [("fresh", "plain", 1)] + PAIR + [("fresh", "plain", 2)],
    "small": DEV + PAIR,
    "compact": DEV + PAIR,
}
SETS = {"dev": confirmation, "fresh": fresh}


def key(model, stage, mode, run):
    return f"{model}-{stage}-{mode}-{run}"


def questions(stage, mode):
    return [PREFIXES[mode] + s for s in SETS[stage].questions()]


def order(stage, run):
    ids = list(range(1, 1 + len(SETS[stage].TASKS)))
    return ids if run == 1 else ids[::-1]


def commands(stage, run):
    # The prefix is added by --code on the actual Mac client.
    prompts = questions(stage, "plain")
    for i in order(stage, run):
        yield "/ask " + json.dumps(prompts[i-1], ensure_ascii=False)
        yield "/stats"
        yield "/avx"
    yield "/detach"


def inputs(stage, mode):
    if stage == "dev":
        data = [json.loads(s) for s in (PREV / "confirm.jsonl").read_text().splitlines()]
        rows = data[:12] if mode == "plain" else data[12:]
        assert [r["Prompt"] for r in rows] == questions(stage, mode)
        return [r["InputIDs"] for r in rows]
    data = json.loads((HERE / "fresh.ids.json").read_text())
    assert len(data) == 16
    return data[:8] if mode == "plain" else data[8:]


@dataclass
class Trial:
    task: int
    prompt: tuple
    used: int
    output: tuple
    response: str
    eos: bool
    first: float
    decode: float
    jobs: int
    rows: int
    verdict: str
    details: str

    @property
    def total(self):
        return self.first + self.decode


def records(path):
    for raw in path.read_text().splitlines():
        s = raw.removeprefix("> ")
        if s.startswith("NUC timing "):
            yield s.split()[1:]
        elif s.startswith(("ERROR", "MODEL ", "INPUT ", "PREFIX ", "TOKEN ", "DONE ",
                           "STATS ", "AVX2 ", "DETACHED", "KERNEL ", "REUSE ")):
            assert not s.startswith("ERROR"), s
            yield s.split()


def trials(path, model, stage, mode, run):
    yield from read_trials(path, model, SETS[stage], inputs(stage, mode), order(stage, run))


def read_trials(path, model, dataset, ids, sequence):
    pending = iter(records(path))
    assert next(pending) == ["REUSE", "1"]
    assert next(pending) == ["KERNEL", "pi-avx2-mp"]
    assert next(pending) == ["MODEL", *MODELS[model].split(), "pi-avx2-mp"]
    prev = []
    layers, width = (24, 1152+896+2*4864+896) if model == "small" else (28, 2048+1536+2*8960+1536)
    for task in sequence:
        prompt = ids[task-1]
        assert next(pending) == ["INPUT", *map(str, prompt)], task
        used = min(common(prev, prompt), len(prompt)-1)
        if used < 2:
            used = 0
        assert next(pending) == ["PREFIX", str(used)], task
        prev = prompt
        tokens, content = [], bytearray()
        row = next(pending)
        while row[0] == "TOKEN":
            tag, a, b, top, runner, data = row
            assert 0 <= int(a) < 151936 and 0 <= int(b) < 151936 and a != b
            assert score(top) >= score(runner)
            assert (data == "-") == (int(a) in (151643, 151645))
            if data != "-":
                content.extend(bytes.fromhex(data))
            tokens.append(tuple(row[1:]))
            row = next(pending)
        n = len(tokens)
        assert 1 < n <= 128 and row in (["DONE", "eos"], ["DONE", "limit"])
        eos = row[1] == "eos"
        assert (n == 128 or eos) and (tokens[-1][-1] == "-") == eos
        assert all(t[-1] != "-" for t in tokens[:-1])
        timing = next(pending)
        assert timing[0] == "timing"
        t = dict(z.split("=") for z in timing[1:])
        assert [int(t[k]) for k in ("inputs", "reused", "predictions")] == [len(prompt), used, n]
        first, decode = float(t["first_s"]), float(t["decode_s"])
        assert 0 < first < 180 and 0 < decode < 180
        assert math.isclose(float(t["predictions_per_s"]), (n-1)/decode, rel_tol=0.0001)
        batches = (len(prompt)-used+15)//16 + n - 1
        jobs = batches * 5 * layers + n
        rows = batches * layers * width + n * 151936
        assert next(pending) == ["STATS", "0", "0", str(jobs), "0"]
        assert next(pending) == ["AVX2", *([str(3*jobs)] * 3), "0", str(rows)]
        # A token cap can split a multi-byte character. The timed sample
        # still counts as a failed response. Never execute or repair its code.
        answer = content.decode(errors="strict" if eos else "replace")
        verdict, why = verify(task, answer, eos, dataset)
        yield Trial(task, tuple(prompt), used, tuple(tokens), answer, eos, first,
                    decode, jobs, rows, verdict, why)
    assert next(pending) == ["DETACHED"] and not list(pending)


def summary(name, rows, detail=True):
    if detail:
        for t in rows:
            print(name, t.task, len(t.prompt), t.used, len(t.output), f"{t.first:.6f}",
                  f"{t.decode:.6f}", t.verdict, t.details)
    correct = sorted(t.task for t in rows if t.verdict == "pass")
    ins = sum(len(t.prompt) for t in rows)
    reuse = sum(t.used for t in rows)
    pred = sum(len(t.output) for t in rows)
    first = [t.first for t in rows]
    total = [t.total for t in rows]
    decode = sum(t.decode for t in rows)
    speed = (pred-len(rows))/decode
    print(name, f"pass={len(correct)}/{len(rows)}", f"ja={sum(i%2 for i in correct)}",
          f"en={sum(1-i%2 for i in correct)}", "pass_ids", correct, dict(Counter(t.verdict for t in rows)))
    print(name, f"input={ins} reuse={reuse} prefill={ins-reuse} pred={pred}",
          f"pred/s={speed:.3f} first_med={median(first):.4f} first_range={min(first):.4f}..{max(first):.4f}",
          f"total_med={median(total):.4f} total_range={min(total):.4f}..{max(total):.4f} sum={sum(total):.4f}")


def main():
    assert __debug__
    p = argparse.ArgumentParser(description=__doc__)
    sub = p.add_subparsers(required=True, dest="action")
    sub.add_parser("prompts")
    sub.add_parser("check")
    sub.add_parser("list")
    for action in ("commands", "audit"):
        cmd = sub.add_parser(action)
        cmd.add_argument("model", choices=RUNS)
        cmd.add_argument("stage", choices=SETS)
        cmd.add_argument("mode", choices=("plain", "B"))
        cmd.add_argument("run", type=int, choices=(1, 2))
        if action == "audit":
            cmd.add_argument("log", type=Path)
    args = p.parse_args()
    assert hashlib.sha256((HERE / "fresh.py").read_bytes()).hexdigest() == "f1826b3c606adef614ae1069917d305c6f89246fb9b139ef542d5a579089dbc0"
    if args.action == "prompts":
        print(json.dumps(questions("fresh", "plain") + questions("fresh", "B"), ensure_ascii=False))
    elif args.action == "check":
        self_test()
        print("fresh test cases", fresh.check())
        for stage in SETS:
            for mode in ("plain", "B"):
                ids = inputs(stage, mode)
                print(stage, mode, len(ids), sum(map(len, ids)))
    elif args.action == "list":
        for model, blocks in RUNS.items():
            for block in blocks:
                print(model, *block)
    else:
        block = (args.stage, args.mode, args.run)
        assert block in RUNS[args.model]
        if args.action == "commands":
            print(*commands(args.stage, args.run), sep="\n")
        else:
            name = key(args.model, *block)
            summary(name, list(trials(args.log, args.model, *block)))


if __name__ == "__main__":
    main()

"""Check every on-wire field before admitting a timing measurement."""
import argparse
import hashlib
import json
import math
from pathlib import Path
from statistics import median
import struct
import sys

HERE = Path(__file__).resolve().parent
PREFIX = json.loads((HERE.parent / "2026-12-27-nuc-coder-15/prefixes.json").read_text())["B"]
A = "pi-avx2-mp"
SIZES = {"dev": 10, "confirm": 12}
LIMITS = {"dev": 128, "confirm": 192, "general": 256, "legacy": 128}
GENERAL = HERE.parent / "2026-12-26-qwen-15tps-plan/heldout.txt"
LEGACY = HERE.parent / "2026-12-27-nuc-coder-balance"
MODEL = "QW41 965310528 100689bc"
EOS = {151643, 151645}


def legacy_board():
    sys.path.insert(0, str(LEGACY))
    import board
    return board


def prompts(stage):
    if stage == "legacy":
        return legacy_board().questions("fresh", "plain")
    if stage == "general":
        ps = GENERAL.read_text().splitlines()
        assert len(ps) == len(set(ps)) == 12
        return ps
    ps = (HERE / f"{stage}.txt").read_text().splitlines()
    assert len(ps) == SIZES[stage] and len(set(ps)) == len(ps)
    return ps


def order(stage, reverse):
    seq = list(range(len(prompts(stage))))
    return seq[::-1] if reverse else seq


def commands(stage, reverse):
    ps = prompts(stage)
    if stage != "legacy":
        print("/status")
    for i in order(stage, reverse):
        print("/ask", json.dumps(ps[i], ensure_ascii=False))
        print("/stats\n/avx")
    print("/detach")


def records(path):
    for line in path.read_text().splitlines():
        s = line.removeprefix("> ")
        assert not s.startswith("ERROR"), s
        if s.startswith("NUC timing "):
            yield s[4:]
        elif s.startswith(("INPUT ", "PREFIX ", "TOKEN ", "DONE ", "REUSE ", "KERNEL ",
                           "DRAFT ", "STATS ", "AVX2 ", "MODEL ", "DETACHED")):
            yield s


def score(bits):
    f = struct.unpack(">f", bytes.fromhex(bits))[0]
    assert math.isfinite(f)
    return f


def common(a, b):
    n = next((j for j, (x, y) in enumerate(zip(a, b)) if x != y), min(len(a), len(b)))
    return 0 if n < 2 else min(n, len(b)-1)


def parse(path, stage, kernel, draft, reverse, *, expected_ids=None,
          model=MODEL, layers=28, body=645120, answers=None):
    reuse = stage != "general"
    if expected_ids is not None:
        ids = expected_ids
    elif stage == "legacy":
        ids = legacy_board().inputs("fresh", "B")
    elif reuse:
        ids = json.loads((HERE / "inputs.json").read_text())[stage]
    else:
        ids = json.loads((HERE / "general.ids.json").read_text())
    it = iter(records(path))
    if reuse:
        assert next(it) == "REUSE 1"
    assert next(it) == "KERNEL " + kernel
    if draft:
        assert next(it) == "DRAFT " + draft.replace(":", " ")
    for _ in range(1 if stage == "legacy" else 2):
        assert next(it) == f"MODEL {model} {kernel}"
    prev = []
    for i in range(len(ids))[::-1 if reverse else 1]:
        raw = next(it)
        assert raw == "INPUT " + " ".join(map(str, ids[i])), (path, i+1, raw[:45])
        reused = common(prev, ids[i]) if reuse else 0
        if reuse:
            assert next(it) == f"PREFIX {reused}"
        prev = ids[i]
        tokens = []
        for line in it:
            if line.startswith("DONE "):
                break
            tag, a, b, x, y, data = line.split()
            assert tag == "TOKEN" and a != b
            assert 0 <= int(a) < 151665 and 0 <= int(b) < 151665
            assert score(x) >= score(y)
            assert (data == "-") == (int(a) in EOS)
            if data != "-":
                assert bytes.fromhex(data)
            tokens.append(line)
        else:
            raise AssertionError("truncated trace")
        n, eos = len(tokens), line == "DONE eos"
        assert line in ("DONE eos", "DONE limit")
        assert 1 < n <= LIMITS[stage] and (eos or n == LIMITS[stage])
        assert eos == tokens[-1].endswith(" -") and not any(t.endswith(" -") for t in tokens[:-1])
        # Raw records preserve both bit strings, the exact byte fragments
        # and the terminal reason. Do not decode or normalize generated code.
        digest = hashlib.sha256("\n".join([raw, *tokens, line]).encode()).hexdigest()
        times = next(it).split()
        assert times[0] == "timing"
        t = dict(w.split("=", 1) for w in times[1:])
        assert [int(t[k]) for k in ("inputs", "reused", "predictions")] == [len(prev), reused, n]
        first, decode = float(t["first_s"]), float(t["decode_s"])
        assert 0 < first < 180 and 0 < decode < 180
        assert math.isclose(float(t["predictions_per_s"]), (n-1)/decode, rel_tol=0.0001)
        tag, prop, hits, calls, fallback = next(it).split()
        assert tag == "STATS" and int(fallback) == 0
        prop, hits, calls = map(int, (prop, hits, calls))
        assert 0 <= hits <= prop and hits < n-1
        if not any(k in kernel for k in ("-guide-", "-copy-")):
            assert prop == hits == 0
        # Each successful speculation saves both the transformer and the head.
        heads = n - hits
        batches = (len(prev)-reused+15)//16 + heads - 1
        assert calls == (5 if kernel == A else 4) * layers * batches + heads
        rows = body * batches + 151936 * heads
        assert next(it) == f"AVX2 {3*calls} {3*calls} {3*calls} 0 {rows}"
        if answers is not None:
            answers[i+1] = b"".join(bytes.fromhex(t.split()[-1]) for t in tokens if not t.endswith(" -"))
        yield dict(task=i+1, inputs=len(prev), reused=reused, n=n, eos=eos, sha256=digest,
                   first=first, decode=decode, proposed=prop, hits=hits, calls=calls)
    assert next(it) == "DETACHED" and not list(it)


def check(a, b):
    assert len(a) == len(b)
    for x, y in zip(sorted(a, key=lambda r: r["task"]), sorted(b, key=lambda r: r["task"]), strict=True):
        for k in ("task", "sha256", "inputs", "n", "eos"):
            assert x[k] == y[k], ("mismatch", k, x, y)


def metrics(rows):
    def total(k):
        return sum(r[k] for r in rows)
    n = total("n")
    sec = total("first") + total("decode")
    return dict(tasks=len(rows), predictions=n, pps=(n-len(rows))/total("decode"),
                first=median(r["first"] for r in rows), seconds=sec, all_pps=n/sec,
                hits=total("hits"), proposed=total("proposed"), calls=total("calls"))


def display(name, rows):
    m = metrics(rows)
    print(f"{name} predictions={m['predictions']} decode_pps={m['pps']:.4f} "
          f"median_first_s={m['first']:.4f} total_s={m['seconds']:.4f} "
          f"all_pps={m['all_pps']:.4f} accepted={m['hits']}/{m['proposed']} "
          f"calls={m['calls']} verified_APs={3*m['calls']}")


def main():
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    p = argparse.ArgumentParser()
    p.add_argument("action", choices=("questions", "inputs", "commands", "audit"))
    p.add_argument("stage", nargs="?", choices=LIMITS)
    p.add_argument("--reverse", action="store_true")
    p.add_argument("--path", type=Path)
    p.add_argument("--kernel", default=A)
    p.add_argument("--draft", default="")
    p.add_argument("--reference", type=Path)
    args = p.parse_args()
    if args.action == "questions":
        if args.stage == "general":
            print(json.dumps(prompts("general"), ensure_ascii=False))
            return
        questions = [q for stage in SIZES for q in prompts(stage)]
        assert len(set(questions)) == len(questions)
        if args.path:
            train = json.loads(args.path.read_text())
            assert len(train) == 320
            assert not {s.splitlines()[-1].strip() for s in train}.intersection(questions)
        print(json.dumps([PREFIX + q for q in questions], ensure_ascii=False))
    elif args.action == "inputs":
        ids = json.load(sys.stdin)
        assert len(ids) == sum(SIZES.values()) and len({tuple(x) for x in ids}) == len(ids)
        print(json.dumps({"dev": ids[:10], "confirm": ids[10:]}, separators=(",", ":")))
    elif args.action == "commands":
        commands(args.stage, args.reverse)
    else:
        rows = list(parse(args.path, args.stage, args.kernel, args.draft, args.reverse))
        if args.reference:
            prev = json.loads(args.reference.read_text())
            assert args.stage == prev["stage"]
            check(rows, prev["rows"])
        display(args.path.stem, rows)
        result = dict(stage=args.stage, kernel=args.kernel, draft=args.draft, reverse=args.reverse, rows=rows)
        args.path.with_suffix(".json").write_text(json.dumps(result, separators=(",", ":")) + "\n")


if __name__ == "__main__":
    main()

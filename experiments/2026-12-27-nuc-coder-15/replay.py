"""Create NUC frames or score a firmware host replay without executing its output."""
import argparse
import json
import math
from pathlib import Path
import struct

from quality import HERE, common, report, requests, self_test

MODES = ["plain", "B"]
MODELS = {
    "small": "QW41 309012032 be34a60c",
    "large": "QW41 965310528 100689bc",
    "compact": "QW4B 868837440 27c86bbd",
}


def frames():
    for mode, _, _, prompt in requests("confirm", MODES):
        session = MODES.index(mode) + 1
        yield f":@{session:016x}128 {prompt.encode().hex()}"


def score(bits):
    assert len(bits) == 8
    x = struct.unpack(">f", bytes.fromhex(bits))[0]
    assert math.isfinite(x)
    return x


def read(path, model):
    log = path.read_text().splitlines()
    assert any(s.endswith("REPLAY " + MODELS[model]) for s in log)
    assert any(s.startswith("test result: ok. 1 passed;") for s in log)
    ref = [json.loads(s) for s in (HERE / "confirm.jsonl").read_text().splitlines()]
    lines = iter(s for s in log if s.startswith(("CASE ", "INPUT ", "PREFIX ", "TOKEN ", "DONE ")))
    prev, last = [], ""
    for j, ((mode, _, _, prompt), base) in enumerate(zip(requests("confirm", MODES), ref, strict=True), 1):
        assert prompt == base["Prompt"]
        assert next(lines) == f"CASE {j}"
        ids = base["InputIDs"]
        assert next(lines) == "INPUT " + " ".join(map(str, ids))
        used = min(common(prev, ids), len(ids) - 1) if last == mode else 0
        if used < 2:
            used = 0
        assert next(lines) == f"PREFIX {used}"
        prev, last = ids, mode
        tokens = []
        text = bytearray()
        for s in lines:
            if s.startswith("DONE "):
                assert s in ("DONE eos", "DONE limit")
                break
            tag, first, second, top, runner, data = s.split()
            assert tag == "TOKEN" and score(top) >= score(runner)
            assert 0 <= int(first) < 151936 and 0 <= int(second) < 151936 and first != second
            assert (data == "-") == (int(first) in (151645, 151643))
            if data != "-":
                text.extend(bytes.fromhex(data))
            tokens.append({"ID": int(first)})
        else:
            raise AssertionError(f"truncated case {j}")
        yield dict(Prompt=prompt, Text=text.decode(), InputIDs=ids, Tokens=tokens,
                   EOS=s == "DONE eos", Used=used,
                   MatchesRef=[t["ID"] for t in tokens] == [t["ID"] for t in base["Tokens"]])
    assert not list(lines)


def summarize(rows):
    report("confirm", MODES, rows)
    n = len(rows) // 2
    for group, mode in enumerate(MODES):
        subset = rows[n*group:n*(group+1)]
        used = sum(r["Used"] for r in subset)
        prefill = sum(len(r["InputIDs"]) for r in subset) - used
        changed = [i for i, r in enumerate(subset, 1) if not r["MatchesRef"]]
        print(mode, "reused", used, "prefill", prefill, "different_from_fp32", changed)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--model", choices=MODELS)
    parser.add_argument("--audit", type=Path)
    args = parser.parse_args()
    assert __debug__
    if args.audit:
        assert args.model
        self_test()
        summarize(list(read(args.audit, args.model)))
    else:
        assert not args.model
        for frame in frames():
            print(frame)

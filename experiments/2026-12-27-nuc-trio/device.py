"""Print local CLI commands or audit a stamped --ram --trace --timing run."""
import argparse
import json
from pathlib import Path
from report import ROOT, Trial, read, report

DEV = ROOT.parent / "2026-12-25-qwen-5tps/holdout.txt"
LONG = ROOT.parent / "2026-12-26-qwen-15tps-plan/heldout.txt"
CANDIDATES = ("pi", "pi-twin", "pi-route", "pi-trio", "pi-wide", "pi-trio-wide",
              "pi-byte", "pi-wide-ffn", "pi-byte-ffn", "pi-trio-ffn",
              "pi-mp", "pi-trio-mp", "pi-wide-mp", "pi-trio-wide-mp")
MODELS = {"QW41": ("309012032", "be34a60c"), "QW4B": ("278139456", "0d780b0f")}


def setup(mode, selected):
    if mode == "screen":
        return CANDIDATES, DEV.read_text().splitlines(), 1, 64, "QW41"
    if mode == "long":
        return ("pi", "pi-wide"), LONG.read_text().splitlines(), 1, 256, "QW41"
    assert selected in CANDIDATES, "choose the measured kernel with --selected"
    if mode == "extra":
        assert selected not in ("pi", "pi-wide")
        return (selected,), LONG.read_text().splitlines(), 1, 256, "QW41"
    if mode == "compact":
        return (selected,), LONG.read_text().splitlines(), 1, 256, "QW4B"
    if mode == "confirm":
        kernels = tuple(dict.fromkeys(("pi", "pi-wide", selected)))
        return kernels, (ROOT / "device.txt").read_text().splitlines(), 2, 96, "QW41"
    if mode == "packed":
        prompts = ["1+1は？ 数字だけで答えて。"] + DEV.read_text().splitlines()
        return tuple(dict.fromkeys(("pi", selected))), prompts, 1, 48, "QW4B"
    raise ValueError(mode)


def trials(kernels, prompts, rounds):
    for r in range(rounds):
        for q, prompt in enumerate(prompts):
            for j in range(len(kernels)):
                yield r+1, q+1, kernels[(q+r+j) % len(kernels)], prompt


def commands(kernels, prompts, rounds, fmt):
    if fmt == "QW4B":
        yield "/swap"
    for _, _, kernel, prompt in trials(kernels, prompts, rounds):
        yield "/kernel " + kernel
        yield "/status"
        yield "/ask " + json.dumps(prompt, ensure_ascii=False)
        yield "/stats"
    if fmt == "QW4B":
        yield "/swap"
    yield "/kernel tile"
    yield "/status"
    yield "/detach"


def records(path):
    time = 0.
    for line in path.read_text().splitlines():
        raw, s = line.split(" ", 1)
        assert float(raw) >= time
        time = float(raw)
        f = s.removeprefix("> ").split()
        if not f:
            continue
        if f[0] == "ERROR":
            raise ValueError(line)
        yield time, f


def read_board(path, kernels, prompts, rounds, limit, fmt):
    pending = iter(trials(kernels, prompts, rounds))
    started = selected = model = reason = info = None
    detached, count = False, 0
    for t, f in records(path):
        if f[0] == "KERNEL":
            assert not started
            selected, model = f[1], None
        elif f[0] == "MODEL":
            model = f[1], f[4]
            assert tuple(f[2:4]) == MODELS[f[1]]
        elif f[0] == "INPUT":
            assert started is None and not detached
            r, q, k, _ = next(pending)
            assert selected == k and model == (fmt, k)
            ids, started = tuple(f[1:]), t
            predictions, elapsed = [], []
        elif f[0] == "TOKEN":
            assert started and not reason
            predictions.append(tuple(f[1:]))
            elapsed.append(t - started)
        elif f[0] == "DONE":
            assert started and not reason
            reason = f[1]
        elif f[:2] == ["NUC", "timing"]:
            assert reason and not info
            info = dict(w.split("=", 1) for w in f[2:])
            assert int(info["inputs"]) == len(ids) and int(info["predictions"]) == len(predictions)
            assert int(info["reused"]) == 0
        elif f[0] == "STATS":
            assert reason and info
            proposed, accepted, calls, failures = map(int, f[1:])
            assert not failures and (calls > 0) == k.endswith("-mp"), (q, k, calls, failures)
            if calls:
                # Each prefill batch has 5 matrix dispatches per layer and
                # only the last batch needs the output head. Every committed
                # decode step except a verified second row adds 120 + 1.
                expected = 120 * ((len(ids)+15)//16) + 1 + 121 * (len(predictions)-1-accepted)
                assert calls == expected, (k, q, calls, expected)
            assert not proposed or k.startswith("pi-trio") or k in ("pi-route", "pi-twin")
            trial = Trial(r, q, fmt, k, ids, predictions, reason, elapsed, proposed, accepted)
            trial.validate(limit)
            yield trial
            count += 1
            started = reason = info = selected = None
        elif f[0] == "DETACHED":
            assert model == ("QW41", "tile")
            detached = True
    assert count and detached and not started and next(pending, None) is None


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("mode", choices=["screen", "long", "extra", "confirm", "packed", "compact"])
    p.add_argument("--selected", choices=CANDIDATES)
    g = p.add_mutually_exclusive_group(required=True)
    g.add_argument("--commands", action="store_true")
    g.add_argument("--log", type=Path)
    a = p.parse_args()
    settings = setup(a.mode, a.selected)
    kernels, prompts, rounds, limit, fmt = settings
    assert len(prompts) == {"screen": 3, "long": 12, "extra": 12, "confirm": 6, "packed": 4, "compact": 12}[a.mode]
    if a.commands:
        print(*commands(kernels, prompts, rounds, fmt), sep="\n")
    else:
        rows = list(read_board(a.log, *settings))
        rates = report(rows, kernels, len(prompts), rounds, limit, fmt)
        if a.mode in ("screen", "packed"):
            host = "dev.log" if a.mode == "screen" else "packed.log"
            reference = {t.question: t for t in read(ROOT / host) if t.kernel == "pi"}
            assert all(t.equal(reference[t.question]) for t in rows)
            print("identical_to_x86_pi", sum(len(t.predictions) for t in rows))
        print("fastest", max(rates, key=rates.get))


if __name__ == "__main__":
    main()

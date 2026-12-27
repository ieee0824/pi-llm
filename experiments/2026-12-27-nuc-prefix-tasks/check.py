"""Switch only RAM-backed models, generate questions, or audit saved traces."""
import json
import sys
from pathlib import Path
from statistics import median
from cases import cases

ROOT = Path(__file__).parent
sys.path.insert(0, str(ROOT.parent / "2026-12-27-nuc-trio"))
from device import MODELS, records
from report import Trial

KERNEL = "pi-trio-wide-mp"
CONDITIONS = {
    "A": ("QW41", "fast", False),
    "B": ("QW41", KERNEL, False),
    "C": ("QW4B", KERNEL, False),
    "E": ("QW4B", KERNEL, True),
    "D": ("QW41", KERNEL, True),
}
CASES = list(cases())


def commands(name):
    fmt, kernel, _ = CONDITIONS[name]
    if fmt == "QW4B":
        print("/swap")
    print("/kernel", kernel)
    print("/status")
    for _, prompt, _ in CASES:
        print("/ask", json.dumps(prompt, ensure_ascii=False))
        print("/stats")
    if fmt == "QW4B":
        print("/swap")
    print("/kernel tile")
    print("/status")
    print("/detach")


def read(folder, name):
    fmt, kernel, reuse = CONDITIONS[name]
    status = active = reason = prefix = None
    detached = False
    previous = ()
    index = 0
    for t, f in records(folder / (name + ".log")):
        if f[0] == "MODEL":
            assert tuple(f[2:4]) == MODELS[f[1]]
            status = f[1], f[4]
        elif f[0] == "INPUT":
            assert active is None and not detached and status == (fmt, kernel)
            ids, active, predictions, times = tuple(f[1:]), t, [], []
        elif f[0] == "PREFIX":
            assert active and reuse and prefix is None
            prefix = int(f[1])
        elif f[0] == "TOKEN":
            assert active and reason is None
            predictions.append(tuple(f[1:]))
            times.append(t - active)
        elif f[0] == "DONE":
            assert active and reason is None
            reason = f[1]
        elif f[0] == "STATS":
            assert active and reason and (prefix is not None) == reuse
            if reuse:
                expected = 0
                for x, y in zip(previous, ids[:-1]):
                    if x != y:
                        break
                    expected += 1
                assert prefix == (expected if expected >= 2 else 0), (name, index, prefix, expected)
            row = Trial(1, index+1, fmt, kernel, ids, predictions, reason, times, int(f[1]), int(f[2]))
            row.validate(32)
            n = len(ids) - (prefix or 0)
            calls = 120 * ((n+15)//16) + 1 + 121 * (row.steps-row.accepted)
            assert int(f[3]) == (0 if name == "A" else calls) and int(f[4]) == 0
            output = b"".join(bytes.fromhex(tok[-1]) for tok in predictions if tok[-1] != "-")
            text = output.decode(errors="replace").strip()
            ok = reason == "eos" and text == CASES[index][2]
            yield row, prefix or 0, text, ok
            previous = ids
            active = reason = prefix = None
            index += 1
        elif f[0] == "DETACHED":
            assert status == ("QW41", "tile")
            detached = True
    assert detached and not active and index == len(CASES) == 24


def report(folder):
    results, latency, rates = {}, {}, {}
    groups = list(dict.fromkeys(g for g, *_ in CASES))
    print("mode q group expected correct reason reused inputs predictions first_s total_s output")
    for name in CONDITIONS:
        trials = list(read(folder, name))
        results[name] = trials
        for i, (row, reused, text, ok) in enumerate(trials):
            assert row.ids == results["A"][i][0].ids
            group, _, ref = CASES[i]
            print(name, i+1, group, ref, int(ok), row.reason, reused, len(row.ids), len(row.predictions),
                  f"{row.elapsed[0]:.6f} {row.elapsed[-1]:.6f}", json.dumps(text, ensure_ascii=False))
        warm = [r for i, (r, *_) in enumerate(trials) if i % 8]
        all_rows = [r for r, *_ in trials]
        latency[name] = median(r.elapsed[0] for r in warm)
        rates[name] = sum(len(r.predictions) for r in all_rows) / sum(r.elapsed[-1] for r in all_rows)
        print(name, f"correct={sum(x[3] for x in trials)}/24 limit={sum(r.reason=='limit' for r in all_rows)}",
              f"warm_first_median={latency[name]:.6f} warm_range={min(r.elapsed[0] for r in warm):.6f}..{max(r.elapsed[0] for r in warm):.6f}",
              f"incl_input={rates[name]:.5f} seconds={sum(r.elapsed[-1] for r in all_rows):.6f}")
        for group in groups:
            sub = [x for x, case in zip(trials, CASES) if case[0] == group]
            assert len(sub) == 8
            print(name, group, f"correct={sum(x[3] for x in sub)}/8",
                  f"warm_median={median(r.elapsed[0] for r, *_ in sub[1:]):.6f}",
                  f"median_reuse={median(x[1] for x in sub[1:])}")
    for a, b in [("A", "B"), ("B", "C"), ("B", "D"), ("C", "E")]:
        pairs = list(zip(results[a], results[b]))
        losses = [i+1 for i, (x, y) in enumerate(pairs) if x[3] and not y[3]]
        gains = [i+1 for i, (x, y) in enumerate(pairs) if y[3] and not x[3]]
        identical = sum([u[0] for u in x[0].predictions] == [u[0] for u in y[0].predictions] for x, y in pairs)
        bits = sum(x[0].equal(y[0]) for x, y in pairs)
        print(a, "to", b, f"lost={losses} gained={gains} IDs={identical}/24 full_bits={bits}/24",
              f"warm_ratio={latency[a]/latency[b]:.5f} incl_input_ratio={rates[b]/rates[a]:.5f}")
        if b in ("D", "E"):
            assert bits == 24


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "--commands":
        commands(sys.argv[2])
    else:
        report(Path(sys.argv[1]) if len(sys.argv) == 2 else ROOT)

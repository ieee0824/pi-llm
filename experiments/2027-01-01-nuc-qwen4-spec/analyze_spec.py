"""Check the complete benchmark matrix and recompute per-mode measurements."""
import argparse
import json
from pathlib import Path
from statistics import median

HERE = Path(__file__).resolve().parent
KEYS = ("smoke-t1", "jp-t1", "jp-t2", "code-t1", "edit-t1", "copy-t1")
EFI = "278d9d8e996de6fa8d62b008fccc21534bbf22e515a115819824bc45e6af4ffa"


def require(ok, reason):
    if not ok:
        raise ValueError(reason)


def spread(values):
    return dict(median=median(values), low=min(values), high=max(values))


def sample(r, baseline):
    n = r["predictions"] - 1
    require(n > 0 and r["tps"] > 0 and r["hz"] > 0, "empty continuation")
    two, four, proposed, accepted = r["spec"]
    singles = n - two - four - accepted
    require(min(*r["spec"], singles) >= 0 and accepted <= proposed == two + 3 * four
            and (r["mode"] or not proposed)
            and (r["mode"] not in (1, 4) or not four), "spec counters")
    evaluated = n + proposed - accepted
    require(evaluated == r["evaluated"] == singles + 2 * two + 4 * four, "verification work")
    d = r["decode"]
    phase = r["phase"]
    require(d[1] == sum(r["opt"][:6]) == phase[4] - phase[1] and
            0 < sum(d[:7]) <= phase[3] - phase[0], "TSC accounting")
    require(len(r["entered"]) == 4 and all(r["entered"]) and r["restored"] == r["entered"],
            "CPU state")
    require(r["audit"] == (r["round"] == 0) and
            all(baseline[k] == v for k, v in r["identity"].items()) and
            (not r["audit"] or r["identity"] == baseline) and
            r["identity"]["predictions"] == baseline["predictions"] and
            r["identity"]["eog"] == baseline["eog"] and
            r["visible"] == n + 1 - int(baseline["eog"]) and
            (baseline["eog"] or baseline["limit"] == n + 1), "different response")
    factor = 1000 / r["hz"]
    return dict(tps=r["tps"], q8_evaluated_ms=d[1] * factor / evaluated,
                q8_committed_ms=d[1] * factor / n, model_ms=(phase[3] - phase[0]) * factor / n,
                vocab_ms=r["opt"][0] * factor / n, experts_ms=d[4] * factor / n,
                first_s=r["first_s"], full_tps=r["visible"] / r["total_s"])


def analyze(doc):
    require(doc["efi"] == EFI and set(doc["runs"]) == set(KEYS), "missing or different experiment")
    runs = doc["runs"]
    extra = runs["jp-t1"]["also_audit"]
    check = runs["jp-t2"]["control"]
    refs = HERE.parent / "2026-12-31-nuc-qwen4-session-cache/measurements.json"
    reference = json.loads(refs.read_text())["references"][check["input_hash"]]
    require(check == extra["control"] and all(check[k] == v for k, v in reference.items()),
            "different 400-token reference")
    require([(r["round"], r["mode"]) for r in extra["rows"]] ==
            [(0, i) for i in range(4)], "missing long audits")
    for r in extra["rows"]:
        sample(r, check)
    res = {}
    seen = set()
    for key, length in zip(KEYS, (12, 64, 400, 64, 256, 64), strict=True):
        run = runs[key]
        require(run["plan"] == "nt-ar-bc-du16-tvfast" and run["prefill"] == "mix4"
                and run["opt"] == "Q4 OPT 2 770000" and run["qsa"] == 7
                and run["limit"] == length == run["control"]["limit"]
                and run["case"] == key.split("-")[0] and run["slots"] == 2
                and run["input_hash"] == run["control"]["input_hash"]
                and (run["input_hash"] in seen) == (key == "jp-t2"), "input or settings")
        seen.add(run["input_hash"])
        regular = [0, 1, 2, 3]
        if key == "jp-t2":
            scores = res["jp-t1"]["modes"]
            best = max("123", key=lambda m: scores[m]["tps"]["median"])
            modes = [0, int(best)]
        elif key == "smoke-t1":
            modes = [0, 4, 5, 1, 2, 3]
        else:
            modes = [0, 2, 3] if key == "edit-t1" else regular
        rounds = 1 if key == "smoke-t1" else 2
        expected = [] if key == "jp-t2" else [(0, m) for m in modes]
        for i in range(1, rounds + 1):
            expected.extend((i, m) for m in (modes if i == 1 else reversed(modes)))
        require(expected == [(r["round"], r["mode"]) for r in run["rows"]], "trial order")
        results = {str(m): [] for m in modes}
        counts = {}
        for i, r in enumerate(run["rows"]):
            mode = str(r["mode"])
            skip = 48 if key == "smoke-t1" else 4160
            if i == 0 and key != "jp-t2":
                skip = 0
            require(r["skipped"] == skip and r["inputs"] == (64 if key == "smoke-t1" else 4182),
                    "unexpected cache hit")
            measurements = sample(r, run["control"])
            if not r["audit"]:
                results[mode].append(measurements)
            require(counts.setdefault(mode, r["spec"]) == r["spec"], "non-deterministic proposals")
        if key == "jp-t2":
            for r in extra["rows"]:
                if str(r["mode"]) in counts:
                    require(counts[str(r["mode"])] == r["spec"], "different 400-token proposals")
        reports = {}
        for m, data in results.items():
            values = {k: spread([x[k] for x in data]) for k in data[0]}
            two, four, proposed, accepted = counts[m]
            reports[m] = dict(**values, two=two, four=four, proposed=proposed, accepted=accepted,
                              acceptance=accepted/proposed if proposed else None,
                              improvement_pct=100 * (values["tps"]["median"] /
                                median(x["tps"] for x in results["0"]) - 1))
        res[key] = dict(modes=reports, audited=len(expected) - rounds * len(modes),
                        predictions=run["rows"][-1]["predictions"], rounds=rounds)
    return res


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("source", type=Path, help="samples.json or private benchmark directory")
    p.add_argument("--export", type=Path, help="write checked logs without raw tokens or session scopes")
    a = p.parse_args()
    if a.source.is_dir():
        # Bind exported data to the actual signed handoff in the same lab.
        boot = (a.source.parent / "board.log").read_text().splitlines()
        require(boot[0] == f"Q4 SPEC candidate {EFI}" and
                boot[-1].startswith("Q4_SWITCH_OK "), "unverified guest")
        runs = {k: json.loads((a.source/k/"run.json").read_text()) for k in KEYS}
        data = dict(efi=EFI, runs=runs)
    else:
        data = json.loads(a.source.read_text())
    summary = analyze(data)
    if a.export:
        with a.export.open("x") as f:
            print(json.dumps(data, sort_keys=True, separators=(",", ":"), allow_nan=False), file=f)
    print(json.dumps(summary, indent=2, allow_nan=False))


if __name__ == "__main__":
    main()

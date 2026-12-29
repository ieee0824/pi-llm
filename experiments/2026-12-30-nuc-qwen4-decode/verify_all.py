"""Recheck E, F, G and the continuation experiment. No network or model files."""
from collections import Counter
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import decode
from audit import audit
from batch import SMP
from bench import match
from followup import F_SEED, F_PREFIX, G, LIMIT, run as followup
from measure import VOCAB
from probes import require
from selection import choose

E = SMP / "results"
TAIL = HERE / "results"
COUNT_FIELDS = ("n", "detailed", "predictions", "audited_predictions", "audited_positions")


def check_saved(report, expected):
    actual = json.loads(json.dumps(report, allow_nan=False))
    require(actual == json.loads(expected.read_text()), f"saved report differs: {expected.name}")


def add_reference(seen, r):
    # The same short prompt was decoded to EOG with two different generation limits.
    key = tuple(r["input"])
    if key in seen:
        prev = seen[key]
        require(prev["eog"] and r["eog"], "cannot deduplicate truncated runs")
        match(prev, dict(r, case=prev["case"], limit=prev["limit"]))
        require(prev["logits"] == r["logits"], "different repeated reference scores")
    else:
        seen[key] = r


def references():
    seen = {}
    files = (E / "ref-check", E / "ref-long", E / "ref-confirm",
             F_SEED / "ref-seed-confirm", F_PREFIX / "ref-prefix-confirm",
             G / "ref-confirm", LIMIT / "ref-limit", TAIL / "ref")
    for folder in files:
        refs = json.loads((folder / "result.json").read_text())
        for value in ([refs] if "tokens" in refs else refs.values()):
            add_reference(seen, value.get("reference", value))
    n = sum(len(r["tokens"]) for r in seen.values())
    return dict(prompts=len(seen), predictions=n, vocabulary=VOCAB, scores=n * VOCAB)


def check():
    selection = choose(E, E / "tie")
    check_saved(selection, SMP / "selection.json")
    e = audit(E, "serving", selection["winner"], previous=SMP / "preliminary")
    check_saved(e, SMP / "audit.json")
    fg = followup("limit")
    check_saved(fg, SMP / "followup.json")
    require(fg["mode"] == decode.MODE and fg["reuse"] and fg["prefill"] == decode.METHOD,
            "different adopted settings")
    control = decode.verified(TAIL, False)
    rows, info = decode.replay_stage(TAIL / "time", "time", False, control)
    decode.compare(rows, TAIL / "ref/result.json")
    info.update(reference_checked=True, **decode.summarize(rows))
    check_saved(info, HERE / "summary.json")

    # Only include the paths whose protocol records were verified above.
    groups = {
        "E": [E / stage for stage in e["by_stage"]] + [E / "tie"],
        "F": [F_SEED / k for k in ("warm", "seed", "seed-confirm")]
             + [F_PREFIX / k for k in ("prefix", "prefix-confirm")],
        "G": [G / k for k in ("warm", "develop", "edge", "confirm")] + [LIMIT / "limit"],
        "continuation": [TAIL / "check", TAIL / "time"],
    }
    counts = {}
    total = Counter()
    for label, paths in groups.items():
        runs = [json.loads(s) for path in paths for s in (path / "runs.jsonl").read_text().splitlines()]
        detailed = [r for r in runs if r["audit"]]
        c = dict(n=len(runs), detailed=len(detailed),
                 predictions=sum(len(r["tokens"]) for r in runs),
                 audited_predictions=sum(len(r["tokens"]) for r in detailed),
                 audited_positions=sum(len(r["input"]) + len(r["tokens"]) - 1 for r in detailed))
        counts[label] = c
        total.update(c)
    for k in COUNT_FIELDS:
        require(counts["F"][k] + counts["G"][k] == fg["total"][k], "follow-up count")
    return dict(groups=counts, total=dict(total), unique_mac=references())


if __name__ == "__main__":
    print(json.dumps(check(), indent=2, allow_nan=False))

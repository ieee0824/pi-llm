"""Aggregate complete board groups. Keep repeats paired by task ID."""
import argparse
import json
from pathlib import Path
from statistics import median

from board import HERE, PREV, RUNS, SETS, key, summary, trials


def changed(left, right, scores=False):
    left, right = [{r.task: r for r in rows} for rows in (left, right)]
    assert set(left) == set(right)
    if scores:
        return sorted(i for i in left if left[i].output != right[i].output)
    return sorted(i for i in left if [t[0] for t in left[i].output] != [t[0] for t in right[i].output])


def compare(groups, stage, m1, m2, mode1="B", mode2="B"):
    for run in range(1, 3 if stage == "fresh" else 2):
        k1 = key(m1, stage, mode1, run)
        k2 = key(m2, stage, mode2, run)
        a, b = groups[k1], groups[k2]
        x, y = [sum(t.total for t in rr) for rr in (a, b)]
        sa, sb = [sum(len(t.output)-1 for t in rr)/sum(t.decode for t in rr) for rr in (a, b)]
        passed_a, passed_b = [{r.task for r in rr if r.verdict == "pass"} for rr in (a, b)]
        print(k1, "to", k2, f"time_pct={(y/x-1)*100:.2f}", f"speed_pct={(sb/sa-1)*100:.2f}",
              "changed", changed(a, b), "gained", sorted(passed_b-passed_a), "lost", sorted(passed_a-passed_b))


def audit(path):
    self_check = []
    groups = {}
    for model, runs in RUNS.items():
        for block in runs:
            name = key(model, *block)
            data = groups[name] = list(trials(path / f"{name}.log", model, *block))
            summary(name, data, detail=False)
            self_check += data
    assert len(self_check) == 136
    print("questions", len(self_check), "predictions", sum(len(t.output) for t in self_check),
          "jobs", sum(t.jobs for t in self_check), "rows", sum(t.rows for t in self_check))
    for mode, model in [("plain", "large"), ("B", "large"), ("B", "small"), ("B", "compact")]:
        a, b = [groups[key(model, "fresh", mode, i)] for i in (1, 2)]
        print(model, mode, "changed_on_repeat", changed(a, b), "score_changes", changed(a, b, True))
        both = a + b
        med = median(t.total for t in both)
        first = median(t.first for t in both)
        total = sum(t.total for t in both)
        rate = sum(len(t.output)-1 for t in both) / sum(t.decode for t in both)
        print(model, mode, f"pred/s={rate:.4f}", f"first_med={first:.4f}", f"total_med={med:.4f}",
              f"mean_group_total={total/2:.4f}", f"range={min(t.total for t in both):.4f}..{max(t.total for t in both):.4f}")
    for stage in SETS:
        compare(groups, stage, "small", "large")
        compare(groups, stage, "large", "large", "plain", "B")
        compare(groups, stage, "large", "compact")
    # Compare the physical CPU and host runs for all available large prompts,
    # including both logits and the output byte sequence at every position.
    host = (PREV / "large.log").read_text().splitlines()
    tokens = [tuple(s.split()[1:]) for s in host if s.startswith("TOKEN ")]
    dev = groups["large-dev-plain-1"] + groups["large-dev-B-1"]
    device = [tok for r in dev for tok in r.output]
    print("large_host_tokens", len(tokens), "physical_tokens", len(device),
          "bit_exact", tokens == device)
    vm = (PREV / "vm.log").read_text().splitlines()
    guest = [tuple(s.split()[1:]) for s in vm if s.startswith("TOKEN ")][-35:]
    print("vm_code_task6_bit_exact", guest == list(dev[17].output))
    for stage in ("dev", "fresh"):
        for model in RUNS:
            group = groups[key(model, stage, "B", 1)]
            print(stage, model, "misses")
            for r in group:
                if r.verdict != "pass":
                    print(r.task, r.verdict, r.details, json.dumps(r.response, ensure_ascii=False))


if __name__ == "__main__":
    assert __debug__
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("path", type=Path, nargs="?", default=HERE)
    audit(p.parse_args().path)

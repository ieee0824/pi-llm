"""Run frozen QW41 prompts serially or audit the saved answers offline."""
import argparse
import ast
from collections import Counter
import json
from pathlib import Path

from prepare import HERE, LARGE, OUT, ROOT, SMALL, SNAP, digest, read_json, run, runner

CASES = HERE / "cases.json"
CASE_SHA = "da470e47effc887e5c2e06ccc6c8388de1ada8d8c38bf49af1bdb6315ba757b7"
BASE_SHA = "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf"


def tree(s):
    # Never evaluate a generated answer. A comment is extra output.
    if not s or "\n" in s or "#" in s or len(s) > 1000:
        return None
    try:
        return ast.dump(ast.parse(s, mode="eval"))
    except (SyntaxError, ValueError, RecursionError):
        return None


def score(kind, allowed, row):
    answer = row["Text"].strip()
    if not row["EOS"]:
        return False
    if kind == "expr":
        return tree(answer) in {tree(x) for x in allowed}
    return answer in allowed


def generate(model, image, prompts, dest):
    with dest.open("x", encoding="utf-8") as f:
        run(runner(model), "-src", SNAP/model, "-variant", "ref", "-model", image,
            "-prompts", prompts, "-length", "32", stdout=f)


def check(cases, folder):
    old_ids, prior = {}, {}
    for name in [SMALL, LARGE]:
        path = folder / (name + ".jsonl")
        data = [json.loads(x) for x in path.read_text().splitlines()]
        assert len(data) == len(cases)
        right, categories = set(), Counter()
        limits = 0
        print("model case area correct steps stop answer")
        for i, ((kind, prompt, answers), row) in enumerate(zip(cases, data), 1):
            assert row["Prompt"] == prompt and row["InputIDs"]
            assert old_ids.setdefault(i, row["InputIDs"]) == row["InputIDs"]
            n = len(row["Tokens"])
            assert 1 <= n <= 32 and (row["EOS"] or n == 32)
            assert all((tok["ID"] in (151645, 151643)) == (j == n and row["EOS"])
                       for j, tok in enumerate(row["Tokens"], 1))
            passed = score(kind, answers, row)
            limits += int(not row["EOS"])
            if passed:
                right.add(i)
                categories[kind] += 1
            print(name, i, kind, int(passed), n, "eos" if row["EOS"] else "limit",
                  json.dumps(row["Text"], ensure_ascii=False))
        print(name, f"all={len(right)}/24 code={categories['expr']+categories['read']}/16",
              *(f"{k}={categories[k]}/8" for k in ("expr", "read", "ja")), f"limit={limits}")
        prior[name] = right
    print("gained", sorted(prior[LARGE]-prior[SMALL]))
    print("lost", sorted(prior[SMALL]-prior[LARGE]))
    print("both", sorted(prior[LARGE]&prior[SMALL]))


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--generate", type=Path, help="write new traces to an unused directory")
    a = p.parse_args()
    assert __debug__ and digest(CASES) == CASE_SHA
    items = read_json(CASES)
    assert Counter(x[0] for x in items) == {"expr": 8, "read": 8, "ja": 8}
    assert len({x[1] for x in items}) == 24
    for kind, _, accepted in items:
        if kind == "expr":
            assert all(tree(x) for x in accepted)
    if a.generate:
        target = a.generate.resolve()
        target.mkdir(parents=True, exist_ok=False)
        prompts = target / "inputs.json"
        prompts.write_text(json.dumps([x[1] for x in items], ensure_ascii=False))
        baseline = ROOT/"build/qwen/boot/model.sfm"
        assert digest(baseline) == BASE_SHA
        candidate = OUT/LARGE/"boot/model.sfm"
        assert candidate.stat().st_size == 965310528
        assert digest(candidate) == "37eb09756d4176bfdb866cae96a93671af67d8a88ec1f42780473970f9399993"
        generate(SMALL, baseline, prompts, target / (SMALL + ".jsonl"))
        generate(LARGE, candidate, prompts, target / (LARGE + ".jsonl"))
        check(items, target)
    else:
        check(items, HERE)

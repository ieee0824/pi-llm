"""One additional single-CPU reference per fresh input. Never time it as a contender."""
import argparse
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import steady_study as t
from steady_study import s, l, q8, require
import diagnose

CASES = (*s.CASES, *l.CASES, *t.CASES)
FINAL = ("buckets", "cycling")


def check(key, root=None, *, live=False):
    require(key in (*CASES,*FINAL) and (not live or root), "unknown or unavailable control")
    archive, out = HERE/"results", "paired"
    if key in s.CASES:
        study, local = s, "."
    elif key in l.CASES:
        study, local = l, "next"
    elif key in t.CASES:
        study, local = t, "paired"
    else:
        sys.path.insert(0, str(HERE.parent/"2026-12-30-nuc-qwen4-sustained"))
        import sustained as study
        require(tuple(study.CASES) == FINAL, "changed final prompts")
        local = out = "sustained"
        archive = study.HERE/"results"
    source = root/local if root else study.HERE/"results"
    data = study.run(source, key, raw=bool(root))
    audits = [r for r in q8.read_rows(source/key) if r["case"]==key and r["audit"]]
    require(len(audits) == len(data["results"]) >= 2 and
            {r["mode"] for r in audits} == set(data["results"]), "missing board audits")
    for alternative in audits[1:]:
        q8.match(audits[0], alternative)
    dest = (root/out if root else archive)/"control"/key
    if live:
        dest.mkdir(parents=True, exist_ok=False)
    # The shared helper checks the wire, state, tokens, digests and CPU count.
    # Its historical raw comparison knows only two older cases. Compare the
    # bytes against these exact inputs here instead.
    baseline = diagnose.check_control(dest, audits[0], live=live, raw=False)
    for alternative in audits[1:]:
        q8.match(baseline, alternative)
    if root:
        payload = (dest/"diagnose"/"base.f32").read_bytes()
        q8.verify(baseline, payload)
        require(payload == (source/key/(key+".f32")).read_bytes(),
                "base vs optimized first score array")
    result = dict(case=key, inputs=len(baseline["input"]), predictions=len(baseline["tokens"]),
                  eog=baseline["eog"], scores=baseline["stats"]["logits"],
                  routes=baseline["stats"]["routes"], first=baseline["sha256"])
    q8.verify_summary(dest, result, live)
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("cases", nargs="+", choices=(*CASES,*FINAL))
    parser.add_argument("--local", type=Path, help="p scratch root for raw comparisons")
    parser.add_argument("--run", action="store_true")
    a = parser.parse_args()
    for key in a.cases:
        entry = check(key, a.local, live=a.run)
        print("BASE_OK", key, entry["predictions"], entry["scores"], flush=True)

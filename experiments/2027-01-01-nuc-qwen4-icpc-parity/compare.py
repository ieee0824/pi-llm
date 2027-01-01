"""Replay selected ICPC misses with pinned llama.cpp CPU; never run answer code."""
from collections import Counter
import csv
import hashlib
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
ICPC = HERE.parent / "2027-01-01-nuc-qwen4-icpc"
sys.path.insert(0, str(ICPC))
from bench import LIMIT, read_questions, source
from inputs import digest
from measure import CACHE, FILES, local, name, require
from terminal import display, encode_question, vocabulary


def first_diff(a, b):
    for i, (x, y) in enumerate(zip(a, b)):
        if x != y:
            return i
    return None if len(a) == len(b) else min(len(a), len(b))


def replay(root, out):
    with (ICPC / "results.csv").open() as f:
        rows = {row["problem"]: row for row in csv.DictReader(f)}
    require(len(rows) == 44, "missing ICPC cases")
    counts = Counter()
    for row in rows.values():
        capped = row["limit_hit"] == "True"
        positions = int(row["input_tokens"]) + int(row["visible"]) - int(capped)
        mask = "above" if positions > 2051 else "within"
        status = "passed" if row["verdict"] == "AC" else "failed"
        counts[f"{mask}_{status}_{'limit' if capped else 'ended'}"] += 1
    print(dict(counts))
    for index, (size, sha) in enumerate(FILES, 1):
        path = CACHE / name(index)
        require(path.stat().st_size == size, "shard size")
        with path.open("rb") as f:
            require(hashlib.file_digest(f, "sha256").hexdigest() == sha, "shard digest")
        print("verified shard", index)
    questions = read_questions(root)
    pieces = vocabulary()
    summary = {"position_counts": dict(counts), "comparisons": {}}
    for problem in ("2025B", "2026A"):
        log = json.loads((root / "raw" / (problem + ".json")).read_text())
        target = log["result"]
        ids = encode_question(questions[problem], LIMIT)
        row = rows[problem]
        require(ids == target["input"] and target["limit"] == LIMIT and log["draft_enabled"]
                and row["prompt_sha256"] == digest(questions[problem].encode()), "input mismatch")
        submitted = (ICPC / "answers" / f"{problem}.py.txt").read_bytes()
        require(digest(submitted) == row["code_sha256"] and source(log["raw"]).encode() == submitted,
                "submission mismatch")
        work = out / problem
        work.mkdir(parents=True)
        print(problem, "begin", len(ids))
        ref = local(work, "reference", ids, LIMIT, False)
        nuc = list(map(tuple, target["tokens"]))
        mac = ref["tokens"]
        raw = b"".join(pieces[t[0]] for t in mac[:len(mac)-int(ref["eog"])])
        code = source(display(raw.decode("utf8", errors="replace"))).encode()
        result = dict(inputs=len(ids), nuc_predictions=len(nuc), mac_predictions=len(mac),
                      nuc_end=target["eog"], mac_end=ref["eog"],
                      first_id_diff=first_diff([r[0] for r in nuc], [r[0] for r in mac]),
                      first_top_two_or_score_diff=first_diff(nuc, mac),
                      code_equal=code == submitted, mac_code_sha256=digest(code),
                      nuc_code_sha256=row["code_sha256"], verdict=row["verdict"],
                      mac_s=round(ref["process_s"], 3))
        print(problem, result)
        summary["comparisons"][problem] = result
        (out / "results.json").write_text(json.dumps(summary, indent=2) + "\n")


if __name__ == "__main__":
    replay(Path(sys.argv[1]), Path(sys.argv[2]))

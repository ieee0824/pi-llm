"""Verify receipts against generation logs and export a portable scorecard."""
import argparse
import csv
from datetime import datetime
import json
from pathlib import Path
import statistics
import sys
import zipfile
from collections import Counter

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from bench import read_questions, source, LIMIT, INSTRUCTION
from inputs import PROBLEMS, YEARS, digest
from judge import verify_files, tests
from scorecard import write
from measure import timing
import terminal


def ensure(ok, label):
    if not ok:
        raise ValueError(label)


def read_one(root, name, question, pieces):
    row = json.loads((root / "raw" / f"{name}.json").read_text())
    record = json.loads((root / "judgments" / f"{name}.json").read_text())
    data = row["result"]
    code = source(row["raw"])
    ensure(row["name"] == name == record["problem"] and row["draft_enabled"], name)
    ensure(row["prompt_sha256"] == digest(question.encode()), name + " prompt")
    ensure(record["code_sha256"] == digest(code.encode()), name + " source")
    with zipfile.ZipFile(root / (name[:4] + ".zip")) as archive:
        cases = [inp for inp, _ in tests(archive, name)]
    judged = record["evaluated"]
    ensure([t["file"] for t in judged] == cases[:len(judged)], name + " inputs")
    ensure(record["cases"] == len(cases) and all(t["verdict"] == "AC" for t in judged[:-1])
           and record["verdict"] == judged[-1]["verdict"]
           and (record["verdict"] != "AC" or len(judged) == len(cases)), name + " verdict")
    perf = timing(data)
    pred = [t[0] for t in data["tokens"]]
    ensure(data["limit"] == LIMIT and 0 < len(pred) <= LIMIT
           and (data["eog"] or len(pred) == LIMIT)
           and data["eog"] == (pred[-1] in terminal.EOG)
           and not any(x in terminal.EOG for x in pred[:-1]), name + " termination")
    if pieces is not None:
        ensure(terminal.encode_question(question, LIMIT) == data["input"], name + " input IDs")
        rendered = b"".join(pieces[x] for x in pred[:perf["visible"]]).decode(errors="replace")
        ensure(terminal.display(rendered) == row["raw"], name + " output IDs")
    elapsed = (datetime.fromisoformat(row["finished"]) - datetime.fromisoformat(row["started"])).total_seconds()
    ensure(abs(row["wall_s"] - elapsed) < 1 and row["wall_s"] >= data["total_s"], name + " clock")
    pairs, quads, proposed, accepted = data["draft"]
    ensure(0 <= accepted <= proposed == pairs + 3 * quads, name + " draft")
    title = question.removeprefix(INSTRUCTION).splitlines()[1].strip()
    return dict(problem=name, title=title, verdict=record["verdict"], sample=record["sample"]["verdict"],
                passed=sum(t["verdict"] == "AC" for t in judged), cases=len(cases),
                failed_file="" if record["verdict"] == "AC" else judged[-1]["file"],
                input_tokens=len(data["input"]), visible=perf["visible"], limit_hit=not data["eog"],
                first_s=perf["first_s"], decode_s=perf["decode_s"], wall_s=row["wall_s"], tps=perf["tps"],
                proposed=proposed, accepted=accepted, started=row["started"], finished=row["finished"],
                prompt_sha256=row["prompt_sha256"], code_sha256=record["code_sha256"]), code, record


def summary(rows):
    count = Counter(r["verdict"] for r in rows)
    time_total = sum(r["wall_s"] for r in rows)
    decode = sum(r["decode_s"] for r in rows)
    visible = sum(r["visible"] for r in rows)
    return dict(n=len(rows), solved=count["AC"], percent=round(count["AC"] * 100 / len(rows), 2),
                sample=sum(r["sample"] == "AC" for r in rows), statuses=dict(count),
                limit=sum(r["limit_hit"] for r in rows),
                solved_ids=[r["problem"] for r in rows if r["verdict"] == "AC"],
                input_tokens=sum(r["input_tokens"] for r in rows), visible=visible,
                proposed=sum(r["proposed"] for r in rows), accepted=sum(r["accepted"] for r in rows),
                first_median_s=round(statistics.median(r["first_s"] for r in rows), 3),
                wall_median_s=round(statistics.median(r["wall_s"] for r in rows), 3),
                min_s=round(min(r["wall_s"] for r in rows), 3), max_s=round(max(r["wall_s"] for r in rows), 3),
                total_s=round(time_total, 3), decode_s=round(decode, 3),
                tps=round(sum(max(0, r["visible"]-1) for r in rows) / decode, 3) if decode else None)


def report(root, export):
    verify_files(root)
    questions = read_questions(root)
    rows, codes, judgments = [], {}, []
    pieces = terminal.vocabulary() if export else None
    for name, question in questions.items():
        if not (root / "judgments" / f"{name}.json").exists() and not export:
            break
        item, code, record = read_one(root, name, question, pieces)
        rows.append(item)
        codes[name] = code
        judgments.append(record)
    if not rows:
        return
    stats = {"all": summary(rows)}
    for year in YEARS:
        part = [r for r in rows if r["problem"].startswith(str(year))]
        if part:
            stats[str(year)] = summary(part)
    for group, letters in (("AB", "AB"), ("other", "CDEFGHIJ")):
        part = [r for r in rows if r["problem"][-1] in letters]
        if part:
            stats[group] = summary(part)
    print(rows[-1]["problem"], stats["all"])
    if not export:
        return
    answers = HERE / "answers"
    answers.mkdir(exist_ok=True)
    for name, code in codes.items():
        (answers / f"{name}.py.txt").write_text(code, encoding="utf-8")
    with (HERE / "results.csv").open("w", encoding="utf-8", newline="") as file:
        writer = csv.DictWriter(file, list(rows[0]), lineterminator="\n")
        writer.writeheader()
        for row in rows:
            writer.writerow({k: round(v, 6) if isinstance(v, float) else v for k, v in row.items()})
    for stem, data in (("summary", stats), ("judgments", judgments)):
        (HERE / f"{stem}.json").write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n")
    write(root / "index.html", stats, rows, codes)
    with zipfile.ZipFile(root / "icpc-nuc-2022-2026.zip", "w", zipfile.ZIP_DEFLATED) as archive:
        archive.write(root / "index.html", "index.html")
        for name, code in codes.items():
            archive.writestr("answers/" + name + ".py", code.encode())
        for filename in ("summary.json", "results.csv", "judgments.json", "sources.sha256"):
            archive.write(HERE / filename, filename)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root", type=Path)
    parser.add_argument("--export", action="store_true", help="verify IDs and export only a complete run")
    args = parser.parse_args()
    report(args.root, args.export)

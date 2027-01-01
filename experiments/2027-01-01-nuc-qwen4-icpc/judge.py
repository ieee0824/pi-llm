"""Score the already generated answers, never sending test data back to the guest."""
import argparse
import json
from pathlib import Path
import re
import sys
import time
import zipfile

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from bench import read_questions, source, LIMIT
from inputs import PROBLEMS, digest
from runner import run
from special import SPECIAL, check


def verify_files(root):
    for line in (HERE / "sources.sha256").read_text().splitlines():
        name, expected = line.split()
        if digest((root / name).read_bytes()) != expected:
            raise ValueError(f"source changed: {name}")


def tests(archive, problem):
    year, letter = problem[:4], problem[4]
    prefix = (f"data/{letter}" if year == "2022" else
              f"{letter}/" if year == "2026" else f"judgedata/{letter}/")
    ext = ".in" if year >= "2025" else ""
    answers = sorted(k for k in archive.namelist() if k.startswith(prefix) and k.endswith(".ans"))
    if not answers or len(set(answers)) != len(answers):
        raise ValueError(problem)
    return [(a[:-4] + ext, a) for a in answers]


def sample(root, problem):
    year, letter = problem[:4], problem[4]
    if year >= "2025":
        text = (root / "prompts" / (problem + ".txt")).read_text()
        return tuple((text.split(title + " 1\n", 1)[1].split("\n\n", 1)[0].strip() + "\n").encode()
                     for title in ("Sample Input", "Sample Output"))
    from html import unescape
    text = (root / f"{year}.html").read_text()
    block = text.split(f"<h2>Problem {letter}</h2>", 1)[1].split("(End of Problem", 1)[0]
    blocks = re.findall(r"<pre>(.*?)</pre>", block, re.S)
    if len(blocks) != 2:
        raise ValueError(problem)
    return tuple((unescape(b).strip() + "\n").encode() for b in blocks)


def matches(problem, data, expected, actual):
    if problem in SPECIAL:
        return check(problem, data, expected, actual)
    return expected.split() == actual.split()


def validate(root):
    verify_files(root)
    read_questions(root)
    pairs = 0
    for problem in PROBLEMS:
        data, ref = sample(root, problem)
        if not matches(problem, data, ref, ref):
            raise ValueError("sample " + problem)
        year = problem[:4]
        with zipfile.ZipFile(root / f"{year}.zip") as z:
            cases = tests(z, problem)
            if year >= "2025" and (data, ref) != tuple(z.read(k) for k in cases[0]):
                raise ValueError("sample differs " + problem)
            for inp, ans in cases:
                d, a = z.read(inp), z.read(ans)
                if not d or not a or not matches(problem, d, a, a):
                    raise ValueError(inp)
                pairs += 1
    if pairs != 350:
        raise ValueError(pairs)
    print(f"{len(PROBLEMS)} samples, {pairs} official pairs validated")


def score(problem, code, data, ref, name):
    status, actual, elapsed = run(code, data, seconds=10)
    if status == "OK":
        status = "AC" if matches(problem, data, ref, actual) else "WA"
    return dict(file=name, verdict=status, seconds=round(elapsed, 6), output_sha256=digest(actual))


def judge(root, problem, code):
    year = problem[:4]
    evaluated = []
    with zipfile.ZipFile(root / f"{year}.zip") as z:
        cases = tests(z, problem)
        for inp, ans in cases:
            result = score(problem, code, z.read(inp), z.read(ans), inp)
            evaluated.append(result)
            if result["verdict"] != "AC":
                break
    # Extra diagnostic only. DOMjudge archives already include the statement sample.
    example = (evaluated[0] if year >= "2025" else
               score(problem, code, *sample(root, problem), "statement"))
    return dict(verdict=evaluated[-1]["verdict"], cases=len(cases),
                evaluated=evaluated, sample=example)


def collect(root, follow):
    verify_files(root)
    questions = read_questions(root)
    target = root / "judgments"
    target.mkdir(exist_ok=True)
    for problem in PROBLEMS:
        raw = root / "raw" / (problem + ".json")
        out = target / (problem + ".json")
        if out.exists():
            continue
        while not raw.exists():
            if not follow:
                return
            time.sleep(3)
        row = json.loads(raw.read_text())
        if (row["name"] != problem or row["result"]["limit"] != LIMIT or
                row["prompt_sha256"] != digest(questions[problem].encode())):
            raise ValueError(problem)
        code = source(row["raw"])
        result = judge(root, problem, code)
        result.update(problem=problem, code_sha256=digest(code.encode()), python=sys.version.split()[0])
        temp = out.with_suffix(".tmp")
        temp.write_text(json.dumps(result, indent=2) + "\n")
        temp.replace(out)
        print(problem, result["verdict"], "sample", result["sample"]["verdict"],
              len(result["evaluated"]), "/", result["cases"])


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root", type=Path)
    parser.add_argument("--follow", action="store_true")
    parser.add_argument("--validate", action="store_true")
    args = parser.parse_args()
    if args.validate:
        validate(args.root)
    else:
        collect(args.root, args.follow)

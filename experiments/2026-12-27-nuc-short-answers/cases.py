"""Prepare 24 independent questions for the two resident RAM models."""
from pathlib import Path
import json
import sys

ROOT = Path(__file__).parent
CASES = [tuple(line.split("\t")) for line in (ROOT / "cases.tsv").read_text().splitlines()]
assert len(CASES) == len({q for _, _, q in CASES}) == 24
MODES = {"A": ("QW41", "tile"), "B": ("QW41", "fast"), "C": ("QW4B", "fast"),
         "D": ("QW41", "fast"), "E": ("QW41", "pi"), "F": ("QW4B", "pi")}


def trials(math_only=False):
    for i, (kind, _, question) in enumerate(CASES):
        if math_only and kind != "math":
            continue
        offset = i % 3
        for condition in "ABC"[offset:] + "ABC"[:offset]:
            yield i + 1, condition, question


if __name__ == "__main__":
    if sys.argv[1:] not in ([], ["--math"]):
        raise SystemExit("usage: cases.py [--math]")
    current = "QW41"
    for _, condition, question in trials("--math" in sys.argv):
        fmt, kernel = MODES[condition]
        if current != fmt:
            print("/swap")
            current = fmt
        print("/kernel", kernel)
        print("/status")
        print("/ask", json.dumps(question, ensure_ascii=False))
    if current != "QW41":
        print("/swap")
    print("/kernel tile")
    print("/status")
    print("/detach")

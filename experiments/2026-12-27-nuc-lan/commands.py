"""Generate the preregistered comparison. Start with QW41, previous QW4B."""
import json
from pathlib import Path

KERNELS = {"A": "scalar", "B": "tile", "C": "fast", "D": "tile"}


def trials():
    questions = json.loads(Path(__file__).with_name("holdout.json").read_text())
    assert len(questions) == 3
    for index, question in enumerate(questions):
        assert isinstance(question, str) and question
        for label in "ABCD"[index:] + "ABCD"[:index]:
            yield index + 1, label, question


if __name__ == "__main__":
    compact = False
    for _, label, question in trials():
        if compact != (label == "D"):
            print("/swap")
            compact = not compact
        print("/kernel", KERNELS[label])
        print("/status")
        print("/ask", json.dumps(question, ensure_ascii=False))
    if compact:
        print("/swap")
    print("/kernel tile")
    print("/status")

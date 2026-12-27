"""Generate development comparisons for the existing LAN firmware."""
from pathlib import Path

QUESTIONS = (Path(__file__).parent.parent / "2026-12-25-qwen-5tps/holdout.txt").read_text().splitlines()
CONFIGS = [("QW41", "tile"), ("QW41", "fast"), ("QW4B", "fast"), ("QW4B", "tile")]


def trials():
    assert len(QUESTIONS) == 3
    for i, question in enumerate(QUESTIONS):
        for fmt, kernel in CONFIGS[i:] + CONFIGS[:i]:
            yield i + 1, fmt, kernel, question


if __name__ == "__main__":
    current = "QW41"
    for _, fmt, kernel, question in trials():
        if fmt != current:
            print("/swap")
            current = fmt
        print("/kernel", kernel)
        print("/status")
        print(question)
    if current != "QW41":
        print("/swap")
    print("/kernel tile")
    print("/status")

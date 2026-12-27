"""Exploratory comparison on the 12 published Pi prompts, one NUC session."""
from pathlib import Path
import json
import subprocess
import sys
import time

QUESTIONS = (Path(__file__).parent.parent / "2026-12-26-qwen-15tps-plan/heldout.txt").read_text().splitlines()
CONFIGS = [("QW41", "tile"), ("QW41", "fast"), ("QW4B", "fast")]


def trials():
    assert len(QUESTIONS) == 12
    for i, question in enumerate(QUESTIONS):
        start = i % len(CONFIGS)
        for fmt, kernel in CONFIGS[start:] + CONFIGS[:start]:
            yield i + 1, fmt, kernel, question


def commands():
    fmt = "QW41"
    for _, required, kernel, question in trials():
        if required != fmt:
            yield "/swap"
            fmt = required
        yield "/kernel " + kernel
        yield "/status"
        yield "/ask " + json.dumps(question, ensure_ascii=False)
    if fmt != "QW41":
        yield "/swap"
    yield "/kernel tile"
    yield "/status"
    yield "/detach"


if __name__ == "__main__":
    args = ["./build/pillm", "nuc", "listen", "--addr", "10.0.2.100:24041",
            "--ram", "--length", "256", "--trace", "--timeout", "59m"]
    start = time.monotonic()
    with open(sys.argv[1], "x") as log, subprocess.Popen(
        args, stdin=subprocess.PIPE, stderr=subprocess.PIPE, stdout=subprocess.DEVNULL
    ) as cli:
        sent = False
        done = 0
        for line in cli.stderr:
            msg = line.decode("utf-8").rstrip()
            print(f"{time.monotonic() - start:.6f} {msg}", file=log, flush=True)
            if not sent and msg.startswith("MODEL "):
                if msg != "MODEL QW41 309012032 be34a60c tile":
                    cli.stdin.close()
                    raise RuntimeError("expected original active and compact in previous slot")
                cli.stdin.write(("\n".join(commands()) + "\n").encode())
                cli.stdin.close()
                sent = True
            if msg.startswith("DONE "):
                done += 1
                print(done, msg, flush=True)
        if cli.wait() != 0 or done != 36 or msg != "> DETACHED":
            raise SystemExit("incomplete trial sequence")

"""Prefix each stderr record from pillm --trace with elapsed monotonic seconds."""
import sys
import time


def stamp(lines, output):
    start = time.monotonic()
    for raw in lines:
        print(f"{time.monotonic() - start:.6f} {raw.rstrip()}", file=output, flush=True)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: stamp.py NEW_TRACE.log")
    with open(sys.argv[1], "x", encoding="utf-8") as log:
        stamp(sys.stdin, log)

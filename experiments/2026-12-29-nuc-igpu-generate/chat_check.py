"""Reproduce the two CLI questions and verify visible bytes and CPU/GPU usage."""
import argparse
from hashlib import sha256
import json
from pathlib import Path
import re
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from four_board import require
from four_run import prompts

QUESTIONS = (1, 4)


def sample():
    qs, _, _ = prompts("coding")
    for i in QUESTIONS:
        print(qs[i-1][1])
        print("/stats")
        print("/avx")
    print("/detach")


def check(mode, out, err):
    raw = list(map(json.loads, (HERE/"runs/coding24/observations.jsonl").read_text().splitlines()))
    expected = []
    status = err.read_text()
    require("NUC LOAD" not in status and "NUC resident kernel pi-block-guide-avx2-pool4" in status,
            "expected the same resident kernel")
    for i in QUESTIONS:
        d = raw[i-1]
        require(d["mode"] == "cpu" and d["task"] == i, "bad reference")
        text = b"".join(bytes.fromhex(s.split()[-1]) for s in d["wire"][1:-1]
                        if not s.endswith(" -"))
        print(mode, "task", i, "bytes", len(text), "sha256", sha256(text).hexdigest())
        expected.append(text+b"\n")
    require(out.read_bytes().endswith(b"".join(expected)), "CLI output changed")
    require(status.count("NUC timing inputs=") == 2 and status.count("fallbacks=0") == 2,
            "missing generation or unexpected fallback")
    state = re.findall(r"NUC AVX2 entered=(\d+) changed=(\d+) restored=(\d+) skipped=(\d+)", status)
    require(len(state) == 2 and all(a == c and int(a) >= int(b) > 0 and d == "0"
                                   for a,b,c,d in state), "vector state")
    if mode == "gpu":
        calls = re.findall(r"NUC 4入力 (\d+)回、GPU実行 (\d+)回（残り最大(\d+)回）", status)
        require(len(calls) == 2 and calls[0][:2] == ("0","0") and calls[1][:2] == ("6","6")
                and int(calls[0][2])-int(calls[1][2]) == 6, "CLI GPU routing")
        require("GPU 81920行 / CPU 70016行" in status, "wrong partition")
    else:
        require("GPU実行" not in status, "CPU-only prompt routed to GPU")
    print(mode, "PASS")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("operation",choices=("sample","gpu","cpu"))
    p.add_argument("capture",type=Path,nargs="?")
    args = p.parse_args()
    if args.operation == "sample":
        sample()
    else:
        if args.capture is None:
            p.error("give the directory with stdout and stderr files")
        check(args.operation, args.capture/f"{args.operation}.out", args.capture/f"{args.operation}.status")

"""Identify unrolled loops in the linked release build, before hardware tests."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/"2026-12-30-nuc-qwen4-q8"))
from image import loops, require


def inspect(text):
    found = {}
    expected = {
        (24,2,6,12,0): "q3", (32,2,8,16,0): "q4",
        (16,0,4,8,0): "qs", (16,2,4,8,4): "qp",
    }
    for b in loops(text, max_span=300):
        c = Counter(op for _, op, _ in b)
        width = Counter(arg[:3] for _, op, arg in b if op=="vpdpbusd")
        fmas = sum(n for op,n in c.items() if op.startswith("vfmadd"))
        tag = expected.get((width["zmm"], width["ymm"], c["vcvtph2ps"], fmas,
                            c["prefetcht0"]))
        if tag:
            found.setdefault(tag, []).append(b)
    require(set(found) == set(expected.values()), "missing Q8 schedule")
    report = {}
    for tag, options in found.items():
        b = min(options, key=len)
        # rbp is used as a data pointer or a loop variable in this build.
        # Report its accesses separately for manual verification.
        require(not any(op.startswith("call") or re.search(r"\brsp\b", arg)
                        for _,op,arg in b), "inspect calls or stack accesses")
        report[tag] = dict(start=hex(b[0][0]), end=hex(b[-1][0]), length=len(b),
                           instructions=dict(Counter(op for _, op, _ in b)),
                           rbp=[f"{op} {arg}" for _,op,arg in b if re.search(r"\brbp\b", arg)])
    return report


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("efi", type=Path)
    path = parser.parse_args().efi
    code = subprocess.check_output(["llvm-objdump","-d","--no-show-raw-insn","-M","intel",path],
                                   text=True)
    print(json.dumps(dict(sha256=hashlib.sha256(path.read_bytes()).hexdigest(),
                          loops=inspect(code)), indent=2, sort_keys=True))

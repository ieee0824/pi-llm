"""Check the optimized loops in a stripped UEFI image (pinned compiler)."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys
sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2026-12-29-nuc-qwen-moe"))
from layout import require


def loops(asm, *, max_span=170):
    rows = []
    for line in asm.splitlines():
        item = re.match(r"^([0-9a-f]+):\s+(\w+)\s*(.*)", line)
        if item:
            rows.append((int(item[1], 16), item[2], item[3].strip()))
    index = {addr: i for i, (addr, _, _) in enumerate(rows)}
    for i, (_, op, args) in enumerate(rows):
        if op.startswith("j") and args.startswith("0x"):
            k = index.get(int(args.split()[0], 16), i)
            if 12 <= i - k <= max_span:
                yield rows[k:i + 1]


def scan(asm):
    matches = {}
    for body in loops(asm):
        c = Counter(op for _, op, _ in body)
        vec = [arg[:3] for _, op, arg in body if op == "vpdpbusd"]
        fmadd = sum(n for op, n in c.items() if op.startswith("vfmadd"))
        key = (vec.count("zmm"), vec.count("ymm"), fmadd, c["prefetcht0"])
        loop = {(8, 2, 4, 0): "single", (8, 2, 4, 1): "hint",
                (16, 2, 8, 0): "twin"}.get(key)
        if c["vpmovsdb"] == 8:
            loop = "prepare"
        if loop is None:
            continue
        matches.setdefault(loop, []).append(body)
    require(set(matches) == {"prepare", "single", "twin", "hint"}, "missing kernel")
    result = {}
    for label, bodies in matches.items():
        # Back edges for outer tile loops can include the same arithmetic.
        # Record the tightest one. Hints have an additional guarded branch.
        body = min(bodies, key=len)
        c = Counter(op for _, op, _ in body)
        require(not any(op.startswith("call") or re.search(r"\b(?:rsp|rbp)\b", arg)
                        for _, op, arg in body), "review new call/frame access")
        if label == "prepare":
            require(c["vdivps"] == 2 and c["vcvtps2ph"] == 1 and
                    sum(op == "vcvtps2dq" and "{rn-sae}" in arg for _, op, arg in body) == 8
                    and not any(op.startswith(("vfm", "vfnm")) for op in c),
                    "inspect divisions and round-to-nearest")
        elif label == "hint":
            require(any(op == "prefetcht0" and "0x1000" in args for _, op, args in body),
                    "inspect hint distance")
        result[label] = dict(first=hex(body[0][0]), last=hex(body[-1][0]), static=len(body),
                             instructions=dict(sorted(c.items())))
    return result


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("image", type=Path)
    a = p.parse_args()
    asm = subprocess.check_output(["llvm-objdump", "-d", "--no-show-raw-insn", "-M",
                                   "intel", a.image], text=True)
    print(json.dumps(dict(sha256=hashlib.sha256(a.image.read_bytes()).hexdigest(),
                          loops=scan(asm)), indent=2, sort_keys=True))

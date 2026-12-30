"""Check both full-width BF16 loops in a linked EFI without relying on symbol names."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2026-12-30-nuc-qwen4-q8"))
from image import loops, require


def inspect(text):
    picked = {}
    for b in loops(text, max_span=100):
        c = Counter(ins for _, ins, _ in b)
        if c["vfmadd213pd"] != 16 or c["vbroadcastsd"] != 4:
            continue
        if c["vpmovsxwq"] == c["vpsllq"] == c["vpternlogq"] == 16:
            key = "bc"
        elif c["vpmovzxwd"] == c["vpslld"] == c["vcvtps2pd"] == 16:
            key = "fc"
        else:
            continue
        require(key not in picked and not any(ins.startswith("call") or re.search(r"\brsp\b", a)
                for _, ins, a in b), "inspect duplicate loop, calls or spills")
        picked[key] = dict(first=hex(b[0][0]), last=hex(b[-1][0]), static=len(b),
                           instructions=dict(c))
    require(set(picked) == {"bc", "fc"}, "inspect the new compiler output")
    return picked


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("efi", type=Path)
    image = p.parse_args().efi
    asm = subprocess.check_output(["llvm-objdump", "-d", "--no-show-raw-insn", "-M", "intel",
                                   image], text=True)
    print(json.dumps(dict(sha256=hashlib.sha256(image.read_bytes()).hexdigest(), loops=inspect(asm)),
                     indent=2, sort_keys=True))

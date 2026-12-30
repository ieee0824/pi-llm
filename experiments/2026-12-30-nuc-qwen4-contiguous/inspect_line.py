"""Check the linked Q8 inner loop and completion of streaming state writes."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys

sys.path.insert(0,str(Path(__file__).resolve().parent.parent/"2026-12-30-nuc-qwen4-q8"))
from image import loops, require


def inspect(asm):
    candidates = []
    for b in loops(asm):
        c = Counter(ins for _, ins, _ in b)
        if (c["vpdpbusd"] == 18 and c["vcvtph2ps"] == 4 and c["vfmadd231ps"] == 8
                and any(ins == "add" and arg.endswith(", 0x440") for _, ins, arg in b)):
            candidates.append(b)
    require(candidates, "missing Q8 inner loop")
    b = min(candidates, key=len)
    require(not any(op.startswith("call") or re.search(r"\brsp\b", a) for _, op, a in b),
            "inspect stack spill")
    stores = re.findall(r"^([0-9a-f]+):\s+vmovntps\s", asm, re.MULTILINE)
    fences = re.findall(r"^([0-9a-f]+):\s+sfence\b", asm, re.MULTILINE)
    require(len(stores) == 16 and len(fences) == 1 and int(stores[-1], 16) < int(fences[0], 16),
            "inspect streaming stores and completion")
    return dict(first=hex(b[0][0]), last=hex(b[-1][0]), static=len(b),
                instructions=dict(Counter(op for _,op,_ in b)), stores=stores, fences=fences)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("efi", type=Path)
    path = p.parse_args().efi
    asm = subprocess.check_output(["llvm-objdump","-d","--no-show-raw-insn","-M","intel",path],
                                  text=True)
    print(json.dumps(dict(sha256=hashlib.sha256(path.read_bytes()).hexdigest(), code=inspect(asm)),
                     indent=2, sort_keys=True))

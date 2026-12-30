"""Check three innermost loops in the actual linked EFI, independent of their addresses."""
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


def inspect(text):
    picked = {}
    for b in loops(text,max_span=200):
        ops = Counter(instruction for _,instruction,_ in b)
        if ops["vpdpbusd"]==8 and ops["vpsrad"]==1 and ops["vpmulld"]==1:
            key="d16"
        elif ops["vpmaddubsw"]==8 and ops["vpdpwssd"]==1 and ops["vpaddw"]==7:
            key="w16"
        elif ops["vpmovzxwd"]==ops["vpslld"]==ops["vfmadd231ps"]==8:
            key="u16"
        else:
            continue
        if key not in picked or len(b)<len(picked[key]):
            picked[key]=b
    require(set(picked)=={"d16","w16","u16"},"inspect new compiler output")
    result={}
    for key,b in picked.items():
        require(not any(ins.startswith("call") or re.search(r"\brsp\b",args)
                        for _,ins,args in b),"inspect calls or spills")
        result[key]=dict(first=hex(b[0][0]),last=hex(b[-1][0]),static=len(b),
                         instructions=dict(Counter(ins for _,ins,_ in b)))
    return result


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("efi",type=Path)
    image=p.parse_args().efi
    asm=subprocess.check_output(["llvm-objdump","-d","--no-show-raw-insn","-M","intel",image],text=True)
    print(json.dumps(dict(sha256=hashlib.sha256(image.read_bytes()).hexdigest(),loops=inspect(asm)),
                     indent=2,sort_keys=True))

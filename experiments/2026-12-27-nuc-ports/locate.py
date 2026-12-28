"""Locate QW41 steady-state loops and fail closed on a different code shape.

A jump at the end of the N=1,2 stock path implements a rotated loop. Its
preceding JNE is taken only by bf16 scale panels. N=4 skips an interior
bf16 conversion. Do not linearize an impossible combination of both paths.
"""
from collections import Counter
from hashlib import sha256
import json
from pathlib import Path
import re
import sys

from mca import disassemble, path_asm


def jump(instruction):
    m = re.match(r"j\w+\s+0x([0-9a-f]+)", instruction)
    return int(m[1], 16) if m else 0


def extract(efi):
    assert __debug__
    ins = disassemble(efi)
    keys = list(ins)
    index = {a:i for i,a in enumerate(keys)}
    found = {}
    for i, end in enumerate(keys):
        start = jump(ins[end][0])
        if start not in index or not 260 < end-start < 2100:
            continue
        span = keys[index[start]:i+1]
        loop = [ins[k][0] for k in span]
        ops = [v.split()[0] for v in loop]
        c = Counter(ops)
        split = c["vpmaddubsw"] in (16,32,64)
        dots = c["vpmaddubsw"] if split else c["vpmaddwd"]
        if dots not in (16,32,64) or c["vmulps"] < 2:
            continue
        n = dots//16
        ranges = [(start,end)]
        if split and loop[0].startswith("vmovdqu\tymm13,") and ops[-1]=="jne":
            name = "split"
            assert c["vpmaddwd"]==2*n and c["vpsrlw"]==4 and c["vpaddw"]==14*n
        elif c["vpmovsxbw"] == 16 and loop[0].startswith("vpmovsxbw\tymm13,"):
            name = "expanded"
        elif loop[0].startswith("vmovdqu\tymm11,") and ops[-1] == "jne" and not any(
                op.startswith("j") for op in ops[:-1]):
            assert c["vmovdqu"] == 4
            if c["vpsrad"]:
                name = "fold"
                assert c["vpsrad"] == 2*n and c["vpsrlw"] == 4
            elif c["vpshufb"]:
                name = "shuffle"
                assert c["vpshufb"] == 4 and c["vpsrlw"] == 8
            elif c["neg"]:
                name = "gpr"
                assert c["vmovd"] == n and c["neg"] == n
            else:
                name = "pipe" if ops[1] == "vmovdqu" else "direct"
                assert c["vpsubd"] == n and c["vpsrlw"] == 12
        elif c["vpand"] == c["vpsrlw"] == 12 and any("ymmword ptr [rsp" in s for s in loop):
            if n in (1,2) and ops[-1] == "jmp" and ops[-3] == "jne":
                assert "0x50" in loop[-4] and ops[-2] == "vmovdqu"
                other = jump(loop[-3])
                assert ins[other][0].startswith("vpmovzxwd")
            elif n == 4 and ops[-1] == "jne" and c["vpmovzxwd"] == c["jmp"] == 1:
                j = ops.index("jmp")
                assert ops[j-2:j] == ["jne","vmovdqu"] and "vpmovzxwd" in ins[jump(loop[j-2])][0]
                ranges = [(start,span[j]),(jump(loop[j]),end)]
            else:
                continue
            name = "stock"
        else:
            continue
        body = [v for _,v,_ in path_asm(ins,ranges)]
        assert not any(s.startswith(("vpmovzxwd","vfm","call","nop")) for s in body)
        assert sum(s.startswith("vmulps") for s in body)==2*n
        assert sum(s.startswith("vaddps") for s in body)==n
        key = name+str(n)
        assert key not in found, key
        found[key] = [[hex(a),hex(b)] for a,b in ranges]
    names = "stock gpr direct pipe shuffle fold expanded".split()
    if "split1" in found:
        names.insert(-1,"split")
    order = [k+str(n) for k in names for n in (1,2,4) if k!="fold" or n!=4]
    assert set(order)==set(found), (set(order)-set(found),set(found)-set(order))
    return dict(sha256=sha256(efi.read_bytes()).hexdigest(),loops={k:found[k] for k in order})


if __name__=="__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    print(json.dumps(extract(Path(sys.argv[1])),indent=2))

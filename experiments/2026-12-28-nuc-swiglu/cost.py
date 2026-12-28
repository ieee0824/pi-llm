"""Static, no changes to the release image. Only ELF/COFF syntax is normalized."""
from collections import Counter
import csv
from pathlib import Path
import re
import subprocess
import sys
from static_probe import WORK


def bodies(text):
    code=[]
    starts={}
    label=""
    for line in text.splitlines():
        start=re.match(r"^0+ <(.+)>:$",line)
        if start:
            label=start[1].removeprefix("gate_probe::candidate::")
            code=[]
            starts={}
        match=re.match(r"^\s*([0-9a-f]+):\s+(\S.*)$",line)
        if not match:
            continue
        addr,asm=match.groups()
        asm=asm.split("#")[0].strip()
        starts[int(addr,16)]=len(code)
        code.append(asm)
        branch=re.match(r"jne\s+0x([0-9a-f]+)\b",asm)
        if not branch:
            continue
        dest=int(branch[1],16)
        if dest in starts and len(code)-starts[dest] < 650:
            yield label, hex(dest),code[starts[dest]:-1]


def report(name,start,loop,elements):
    raw=loop+["jne .Lstart"]
    assert not any(re.search(r"\b(?:call|v?fm|v?rcp)",x) for x in raw)
    ops=Counter(s.split()[0] for s in raw)
    asm=".intel_syntax noprefix\n.Lstart:\n"+"\n".join(raw)+"\n"
    (WORK/(name+".s")).write_text(asm)
    result=subprocess.check_output(["llvm-mca","-mcpu=tigerlake","-mtriple=x86_64","-iterations=500"],
                                   text=True,input=asm)
    def num(key):
        return float(re.search("^"+key+r":\s+([\d.]+)",result,re.M)[1])
    assert num("Instructions")==500*len(raw)
    stores=sum("[" in s.split(",")[0] for s in raw)
    loads=sum("[" in s for s in raw)-stores
    spills=sum("[rsp" in s for s in raw)
    divide=ops["divps"]+ops["vdivps"]
    assert divide=={"reference-mul":0,"wide1":2,"wide2":4,"sse":2,"reference":8,"efi":8}[name]
    return dict(name=name,start=start,n=elements,instructions=len(raw),loads=loads,stores=stores,
                stack=spills,div=divide,scalar_cast=ops["cvttss2si"],vector_cast=ops["cvttps2dq"]+ops["vcvttps2dq"],
                uops=num("Total uOps")/500,block=num("Block RThroughput"),cycles=num("Total Cycles")/500,
                cpe=num("Total Cycles")/500/elements)


def rows(dis):
    found=[]
    for label,addr,body in bodies(dis.read_text()):
        stats=Counter(r.split()[0] for r in body)
        if stats["cvttss2si"]==16 and stats["divps"]==8 and stats["mulps"]==40:
            found.append((addr,body))
    (addr,body),=found
    yield report("efi",addr,body,16)
    names={"wide::<1>":("wide1",16),"wide::<2>":("wide2",32),"narrow":("sse",4)}
    for label,addr,body in bodies((WORK/"isolate.s").read_text()):
        if label=="reference":
            part="reference" if any(x.startswith("divps") for x in body) else "reference-mul"
            yield report(part,addr,body,16)
        else:
            name,n=names[label]
            yield report(name,addr,body,n)


def savings(data):
    c={r["name"]:r["cpe"] for r in data}
    for base in ("efi","reference"):
        for var in ("sse","wide1","wide2"):
            saved=c[base]+c["reference-mul"]-c[var]
            yield dict(base=base,variant=var,saved_cpe=round(saved,6),
                       **{f"ms_{ghz}GHz":round(saved*396288/(ghz*1e6),6) for ghz in (2,3,4)},
                       percent_3GHz=round(saved*396288/3e6/57.29*100,5))


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    data=list(rows(Path(sys.argv[1])))
    assert len(data)==6
    for filename,table in [("loops",data),("estimate",list(savings(data)))]:
        with (WORK/(filename+".csv")).open("w",newline="") as f:
            out=csv.DictWriter(f,fieldnames=table[0],lineterminator="\n")
            out.writeheader()
            out.writerows(table)

"""BSP inventory and arithmetic checks on the isolated NUC or an archive."""
import argparse
from pathlib import Path
import re
import sys
HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/"2026-12-29-nuc-3b-body-pair"))
from body_run import STATE, require, connect, numbers

FLAGS = {
    "01.c": {12:"FMA",19:"SSE4.1",20:"SSE4.2",23:"POPCNT",26:"XSAVE",
             27:"OSXSAVE",28:"AVX",29:"F16C"},
    "06.a": {0:"DTS",7:"HWP",19:"HFI"},
    "06.c": {0:"APERF_MPERF"},
    "07.0.b": {3:"BMI1",5:"AVX2",8:"BMI2",16:"AVX512F",17:"AVX512DQ",
               28:"AVX512CD",30:"AVX512BW",31:"AVX512VL"},
    "07.0.c": {1:"VBMI",5:"WAITPKG",6:"VBMI2",8:"GFNI",11:"AVX512_VNNI",
               12:"BITALG",14:"VPOPCNTDQ",25:"CLDEMOTE"},
    "07.0.d": {8:"VP2INTERSECT",22:"AMX_BF16",23:"AVX512_FP16",24:"AMX_TILE",25:"AMX_INT8"},
    "07.1.a": {4:"AVX_VNNI",5:"AVX512_BF16"},
    "0d.1.a": {0:"XSAVEOPT",1:"XSAVEC",3:"XSAVES"},
}


def topology(line):
    tag,*cpus=line.split()
    require(tag=="TOPO" and len(cpus)==4,"topology count")
    rows=[tuple(map(int,c.split(":"))) for c in cpus]
    require(all(len(r)==3 for r in rows) and len({r[0] for r in rows})==4,"APICs")
    a,b,c,d=rows
    require(a[1]==d[1]!=b[1]==c[1] and a[2]!=d[2] and b[2]!=c[2],"physical cores")
    return a[0],b[0],d[0]


def run(ask,depth=False,gqa=False):
    ask("VSTATE",STATE)
    isa=ask("ISA")
    print(isa)
    tag,*entries=isa.split()
    require(tag=="ISA","ISA tag")
    keys=["max","01.acd","06.ac","07.0.abcd","07.1.ad","0a.abd","0d.0.ad","0d.1.a"]
    raw={}
    for desc,entry in zip(keys,entries,strict=True):
        key,literal=entry.split("=")
        require(desc==key,"CPUID order")
        leaf,letters=desc.rsplit(".",1) if desc!="max" else ("0","a")
        for name,text in zip(letters,literal.split(","),strict=True):
            require(re.fullmatch("[0-9a-f]{8}",text),"hex value")
            raw[leaf+"."+name]=int(text,16)
    require(raw["01.a"]==0x806c1 and raw["0d.0.a"]==743,"paired TGL")
    on=[]
    off=[]
    for field,flags in FLAGS.items():
        for bit,label in flags.items():
            (on if (raw[field]>>bit)&1 else off).append(label)
    require({"AVX2","AVX512BW","AVX512F","AVX512VL","AVX512_VNNI","VBMI"}<=set(on),"features")
    print("set",*on)
    print("clear",*off)
    print("PMU version",raw["0a.a"]&255,"general counters",raw["0a.a"]>>8&255,
          "fixed",raw["0a.d"]&31)
    for cmd,want in (("POOLCHECK","POOL OK"),("VNNICHECK","VNNICHECK 72 61824"),
                     ("PAIRCHECK","PAIRCHECK 27 23184"),("FFNCHECK","FFNCHECK 30 15792"),
                     ("INPUTCHECK","INPUTCHECK 24"),("HEADCHECK","HEADCHECK 5 6400 25" if depth else "HEADCHECK 4 5120 20")):
        print(ask(cmd,want))
    if gqa:
        ids=ask("TOPO")
        topology(ids)
        print(ids)
        for mode,count in [("inline",53248),("cores",55296),("sibling",55296)]:
            ask("VSTATE",STATE)
            print(ask("GQACHECK "+mode,f"GQACHECK {mode} {count}"))
    ask("VSTATE",STATE)
    print("PASS")


def audit(path,depth=False,gqa=False):
    lines=iter(path.read_text().splitlines())
    def ask(cmd,want=None):
        require(next(lines)=="> "+cmd,cmd)
        value=next(lines)
        require(want is None or value==want,(cmd,value,want))
        return value
    require(next(lines)=="READY pillm-nuc/1","boot")
    ask("PING","PONG")
    ask("CAPS","RAM 1")
    ask("IGPU SESSION","SESSION id=0 max=24 ready=0")
    run(ask,depth,gqa)
    ask("DETACH","DETACHED")
    require(next(lines,None) is None,"unexpected extra responses")


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("log",type=Path)
    p.add_argument("--live",action="store_true")
    p.add_argument("--depth",action="store_true")
    p.add_argument("--gqa",action="store_true")
    a=p.parse_args()
    if a.live:
        with a.log.open("x") as f,connect(f) as b:
            require(not b.live,"CPU-only app")
            run(b.ask,a.depth,a.gqa)
    else:
        audit(a.log,a.depth,a.gqa)

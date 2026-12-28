"""Ideal TGL execution-resource floor for *only* vector instructions.

For each subset of ports, count the uops that cannot escape that subset.
All such uops require at least count / subset_size cycles. This ignores
integer address/control work, dependency chains and all cache misses.
"""
from collections import Counter
import csv
from pathlib import Path
import re
import sys

HERE=Path(__file__).resolve().parent
MEM={"word":"M16","dword":"M32","qword":"M64","xmmword":"M128","ymmword":"M256"}


def operand(s):
    head=s.strip().split()[0]
    if head in MEM:
        return MEM[head]
    if re.fullmatch(r"[xy]mm[0-9]+",head):
        return head[:3].upper()
    if head.startswith("0x") or head.isdigit():
        return "I8"
    if re.fullmatch(r"(e[a-z]{2}|r\d+d)",head):
        return "R32"
    raise ValueError(s)


def footprint(path,data):
    counts=Counter()
    forms=Counter()
    for row in csv.DictReader(path.open()):
        if not row["instruction"].startswith("v"):
            continue
        name,args=row["instruction"].split(maxsplit=1)
        form=name.upper()+" ("+", ".join(operand(s) for s in args.split(","))+")"
        forms[form]+=1
        measured=data[form]
        parts=measured["ports"].split("+")
        n=0
        for term in parts:
            num,ports=term.split("*p")
            counts[ports]+=int(num)
            n+=int(num)
        assert n==int(measured["uops"]),form
    return counts,forms


def floor(counts):
    subsets={int(sum(1<<int(c) for c in key)):n for key,n in counts.items()}
    results=[]
    for mask in range(1,1024):
        busy=sum(n for subset,n in subsets.items() if mask&subset==subset)
        results.append((busy/mask.bit_count(),-mask.bit_count(),mask))
    cost,_,mask=max(results)
    return cost,"p"+"".join(str(i) for i in range(10) if mask&(1<<i))


def analyze(folder):
    data={r["form"]:r for r in csv.DictReader((HERE/"tgl.csv").open())}
    families="01 15 015 0 5 23 49 78".split()
    yield ("kernel","vector_instructions","vector_uops",*("p"+p+"_only" for p in families),
           "vector_floor_cycles","binding_set","mca_cycles","mca_minus_floor")
    for r in csv.DictReader((folder/"summary.csv").open()):
        counts,forms=footprint(folder/(r["name"]+".csv"),data)
        assert set(counts)<=set(families),counts
        low,ports=floor(counts)
        yield (r["name"],sum(forms.values()),sum(counts.values()),*(counts[p] for p in families),
               round(low,3),ports,r["cycles"],round(float(r["cycles"])-low,3))


if __name__=="__main__":
    csv.writer(sys.stdout,lineterminator="\n").writerows(analyze(Path(sys.argv[1])))

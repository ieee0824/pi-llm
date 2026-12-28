"""Collect linked hot paths and verify them as one offline llvm-mca input."""
import csv
import json
from pathlib import Path
import subprocess
import sys

from port_bounds import footprint

HERE=Path(__file__).resolve().parent


def verify(folder):
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    cmd=["llvm-mca","-mcpu=tigerlake","-mtriple=x86_64","-iterations=100","-json",str(folder/"loops.s")]
    regions=json.loads(subprocess.check_output(cmd))["CodeRegions"]
    count=0
    for row,region in zip(csv.DictReader((folder/"summary.csv").open()),regions,strict=True):
        s=region["SummaryView"]
        assert region["Name"].strip()==row["name"]
        for k,f in [("TotalCycles","cycles"),("TotaluOps","uops"),("Instructions","instructions")]:
            assert round(float(row[f])*100)==s[k],(row["name"],f,s[k])
        assert int(row["madd"])==(2 if row["name"].startswith("split") else 16)*int(row["name"][-1])
        if not row["name"].startswith("stock"):
            assert int(row["spills"])==int(row["reloads"])==0
        count+=1
    assert count==23
    print(count,"linked paths verified: instruction counts, uops, simulated cycles and no candidate YMM spills")


def bundle(source,folder):
    rows=list(csv.DictReader((source/"summary.csv").open()))
    table={r["form"]:r for r in csv.DictReader((HERE/"tgl.csv").open())}
    counts={}
    with (folder/"loops.s").open("w") as f:
        print(".intel_syntax noprefix",file=f)
        for row in rows:
            k=row["name"]
            text=(source/(k+".s")).read_text().removeprefix(".intel_syntax noprefix\n")
            print("# LLVM-MCA-BEGIN",k,file=f)
            print(text.replace(".Lloop",".L"+k),file=f,end="")
            print("# LLVM-MCA-END",k,file=f)
            _,counts[k]=footprint(source/(k+".csv"),table)
    with (folder/"vector_counts.csv").open("w",newline="") as f:
        w=csv.writer(f,lineterminator="\n")
        w.writerow(["form","TGL uops","TGL ports","latency_or_addr","loop_cpi","unrolled_cpi",*counts])
        for form in sorted(set().union(*counts.values())):
            d=table[form]
            w.writerow([form,d["uops"],d["ports"],d["latency_or_addr_cycles"],d["loop_cpi"],
                        d["unrolled_cpi"],*(counts[k][form] for k in counts)])
    verify(folder)


if __name__=="__main__":
    if len(sys.argv)==1:
        verify(HERE/"final")
    else:
        bundle(Path(sys.argv[1]),Path(sys.argv[2]))

"""Linearize QW41 hot paths from the linked EFI. Measure dispatch and port pressure."""
from collections import Counter
import csv
from hashlib import sha256
import json
from pathlib import Path
import re
import subprocess
import sys

HERE = Path(__file__).resolve().parent
BSP4 = "41e6e90e85f62b45dede906163e0206b147c357ae75c88829bf00f3f96c5fef7"
# Address ranges include the loop latch. Skip the bf16 scale block for N=4.
BASE = {"stock1":[(0x1400256ba,0x1400258ad)],
        "stock2":[(0x1400250aa,0x1400254e2)],
        "stock4":[(0x1400247a0,0x1400247fa),(0x14002480a,0x140024d2d)]}


def disassemble(path):
    text = subprocess.check_output(["llvm-objdump", "-d", "--x86-asm-syntax=intel",
                                    "--no-show-raw-insn", str(path)], text=True)
    pairs = [(int(m[1],16), m[2].split("#")[0].strip()) for m in
             re.finditer(r"^([0-9a-f]+):[ \t]+(.+)$", text, re.M)]
    return {a:(asm,b-a) for (a,asm),(b,_) in zip(pairs,pairs[1:])}


def path_asm(ins, ranges):
    for a,b in ranges:
        while True:
            instruction, size = ins[a]
            # llvm-mca processes the sequence linearly. Preserve each
            # predicted branch uop and avoid absolute link addresses.
            if instruction.startswith("j"):
                instruction = instruction.split()[0]+" .Lloop"
            yield a, instruction, size
            if a==b:
                break
            a += size
            assert a<=b


def model(asm, width=None):
    cmd = ["llvm-mca", "-mtriple=x86_64", "-mcpu=tigerlake", "-iterations=100", "-json"]
    if width:
        cmd.append("-dispatch="+str(width))
    out = json.loads(subprocess.check_output(cmd, input=asm, text=True))
    region, = out["CodeRegions"]
    info = region["InstructionInfoView"]["InstructionList"]
    pressure = region["ResourcePressureView"]["ResourcePressureInfo"]
    resources = out["TargetInfo"]["Resources"]
    assert resources[-10:] == ["ICXPort"+str(i) for i in range(10)]
    ports = [[0.]*10 for _ in range(len(info)+1)]
    for p in pressure:
        name = resources[p["ResourceIndex"]]
        if name.startswith("ICXPort"):
            ports[p["InstructionIndex"]][int(name[-1])] += p["ResourceUsage"]
    return region["SummaryView"], info, ports


def metrics(name, ins, ranges, out):
    rows = list(path_asm(ins, ranges))
    body = [inst for a,inst,size in rows]
    src = ".intel_syntax noprefix\n.Lloop:\n"+"".join(f"    {inst} # {a:x}\n" for a,inst,size in rows)
    (out/(name+".s")).write_text(src)
    s, info, ports = model(src)
    assert len(info)==len(body) and s["Iterations"]==100
    with (out/(name+".csv")).open("w", newline="") as f:
        w = csv.writer(f, lineterminator="\n")
        w.writerow(["address","instruction","bytes","uops","lat","rt","load","store",*(f"p{i}" for i in range(10))])
        for ((a,inst,size), i,p) in zip(rows,info,ports):
            w.writerow([hex(a),inst,size,i["NumMicroOpcodes"],i["Latency"],i["RThroughput"],
                        int(i["mayLoad"]),int(i["mayStore"]),*(round(j,2) for j in p)])
    counts = Counter(v.split()[0] for v in body)
    stack = [i for i,v in enumerate(body) if "ymmword ptr [rsp" in v]
    result = dict(name=name,addr=hex(rows[0][0]),instructions=len(body),
                  bytes=sum(b for a,ins,b in rows), uops=int(s["TotaluOps"]/100),
                  spills=sum(info[i]["mayStore"] for i in stack),
                  reloads=sum(info[i]["mayLoad"] for i in stack),
                  load=sum(r["mayLoad"] for r in info),store=sum(r["mayStore"] for r in info),
                  madd=counts["vpmaddwd"],shift=counts["vpsrlw"]+counts["vpsrad"],
                  shuffle=counts["vpshufb"],mask=counts["vpand"],add=counts["vpaddd"],
                  block_rt=round(s["BlockRThroughput"],2),cycles=s["TotalCycles"]/100,
                  dispatch5_cycles=model(src,5)[0]["TotalCycles"]/100)
    result.update({f"p{i}":round(p,2) for i,p in enumerate(ports[-1])})
    return result


def analyze(efi, out, spec=None):
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    binary = sha256(efi.read_bytes()).hexdigest()
    if spec is None:
        assert binary==BSP4, "provide addresses of the actual binary"
        loops = BASE
    else:
        doc = json.loads(spec.read_text())
        assert doc["sha256"]==binary
        loops = {k:[tuple(int(x,16) for x in pair) for pair in v] for k,v in doc["loops"].items()}
    ins = disassemble(efi)
    out.mkdir(parents=True,exist_ok=True)
    rows = [metrics(k,ins,ranges,out) for k,ranges in loops.items()]
    with (out/"summary.csv").open("w", newline="") as f:
        w=csv.DictWriter(f,fieldnames=rows[0].keys(),lineterminator="\n")
        w.writeheader()
        w.writerows(rows)
    print(binary)
    print((out/"summary.csv").read_text(),end="")


if __name__=="__main__":
    analyze(*map(Path,sys.argv[1:]))

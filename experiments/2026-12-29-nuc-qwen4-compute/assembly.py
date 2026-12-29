"""Extract both Q8 eight-row inner loops from a built EFI. No guest needed."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path
import re
import subprocess
import xml.etree.ElementTree as ET


def loops(efi, positions=1):
    asm = subprocess.check_output(["llvm-objdump", "-d", "--no-show-raw-insn",
                                   "-M", "intel", efi], text=True)
    found, seq, index = {}, [], {}
    for line in asm.splitlines():
        match = re.fullmatch(r"\s*([0-9a-f]+):\s+(.+)",line.split("#",1)[0].strip())
        if not match:
            continue
        addr, line = int(match[1],16), " ".join(match[2].split())
        index[addr] = len(seq)
        seq.append(line)
        end = re.match(r"jne 0x([0-9a-f]+)", line)
        if not end:
            continue
        start = int(end[1], 16)
        if start not in index or start >= addr or len(seq)-index[start] > 96*positions:
            continue
        code = seq[index[start]:-1] + ["jne .Lagain"]
        counts = Counter(x.split()[0] for x in code)
        if not (sum(x.startswith("vpdpbusd zmm") for x in code)==8*positions and
                counts["vpermps"]==4*positions and counts["vcvtph2ps"]==2 and counts["vcvtdq2ps"]==4*positions):
            continue
        kind = "offset" if counts["vbroadcasti32x4"]==2*positions else "original"
        if kind in found or counts["vpdpbusd"] != (8 if kind=="offset" else 10)*positions:
            raise ValueError("ambiguous Q8 kernel")
        found[kind] = dict(first=hex(start), last=hex(addr), assembly=code)
    if set(found) != {"offset", "original"}:
        raise ValueError("compiler changed the Q8 instruction mix")
    return found


def simulate(block):
    code = ".intel_syntax noprefix\n.Lagain:\n" + "\n".join(block["assembly"]) + "\n"
    cmd = ["llvm-mca", "-mtriple=x86_64", "-mcpu=tigerlake", "-iterations=200", "--json"]
    document = json.loads(subprocess.check_output(cmd, input=code, text=True))
    region, = document["CodeRegions"]
    summary = region["SummaryView"]
    if summary["Instructions"] != len(block["assembly"]) * 200:
        raise ValueError("skipped instructions")
    block["model"] = summary
    block["counts"] = dict(Counter(ins.split()[0] for ins in block["assembly"]))
    block["memory_operands"] = sum("[" in ins for ins in block["assembly"])
    lengths = {"zmmword":64,"ymmword":32,"xmmword":16,"dword":4}
    block["load_bytes"] = sum(lengths[re.search(r"(\w+word) ptr", ins)[1]]
                              for ins in block["assembly"] if "[" in ins)
    names = document["TargetInfo"]["Resources"]
    block["pressure"] = {names[i["ResourceIndex"]]:i["ResourceUsage"]
                         for i in region["ResourcePressureView"]["ResourcePressureInfo"]
                         if i["InstructionIndex"] == len(block["assembly"])}

def measured(path):
    wanted = {"VPDPBUSD (ZMM, ZMM, ZMM)", "VBROADCASTI32X4 (ZMM, M128)",
              "VSHUFI64X2 (ZMM, ZMM, ZMM, I8)", "VPSUBD (ZMM, ZMM, ZMM)",
              "VPERMPS (ZMM, ZMM, ZMM)", "VPADDD (ZMM, ZMM, ZMM)",
              "VFMADD231PS (ZMM, ZMM, ZMM)", "VCVTDQ2PS (ZMM, ZMM)"}
    out = {}
    for _, node in ET.iterparse(path):
        if node.tag != "instruction":
            continue
        name = node.get("string")
        if name in wanted and node.get("mask")=="0" and node.get("evex")=="1":
            m = node.find("architecture[@name='TGL']/measurement")
            if m is not None:
                out[name] = dict(ports=m.get("ports"), uops=m.get("uops"), cpi=m.get("TP_unrolled"),
                                 latency=[dict(t.attrib) for t in m.findall("latency")],
                                 url="https://"+node.get("url"))
        node.clear()
    if set(out) != wanted:
        raise ValueError("missing TGL forms: " + str(wanted-set(out)))
    return out


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("efi",type=Path)
    p.add_argument("--xml",type=Path)
    p.add_argument("--positions",type=int,choices=(1,2),default=1)
    a=p.parse_args()
    data=loops(a.efi, a.positions)
    for block in data.values():
        simulate(block)
    result=dict(sha256=hashlib.sha256(a.efi.read_bytes()).hexdigest(), loops=data,
                version=subprocess.check_output(["llvm-mca", "--version"],text=True).splitlines()[0])
    if a.positions==2:
        result["positions"]=2
    if a.xml:
        result.update(tgl=measured(a.xml), xml_sha256=hashlib.sha256(a.xml.read_bytes()).hexdigest())
    print(json.dumps(result, indent=2, ensure_ascii=False))


if __name__ == "__main__":
    main()

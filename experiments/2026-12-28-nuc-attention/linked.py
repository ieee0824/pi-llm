"""Inspect the two linked steady-state loops, independently of their addresses."""
from collections import Counter
import csv
import re
import subprocess
import sys
from xml.etree import ElementTree as ET
from pathlib import Path

HERE = Path(__file__).resolve().parent
FORMS = {
    "vmovups": "ZMM, M512", "vmovq": "XMM, M64", "vpunpcklwd": "XMM, XMM, XMM",
    "vshuff64x2": "ZMM, ZMM, ZMM, I8", "vmulps": "ZMM, ZMM, ZMM",
    "vaddps": "ZMM, ZMM, ZMM", "vmovdqu64": "ZMM, M512", "vpandq": "ZMM, ZMM, ZMM",
    "vpslld": "ZMM, ZMM, I8", "vbroadcastss": "ZMM, M32", "vdivps": "ZMM, ZMM, ZMM",
}


def measured(path):
    wanted = {f"{op.upper()} ({args})": op for op, args in FORMS.items()}
    found = {}
    for _, node in ET.iterparse(path):
        if node.tag != "instruction":
            continue
        form = node.get("string")
        if form in wanted:
            op = wanted[form]
            assert ("ZMM" in form) == (node.get("evex") == "1")
            row = node.find("architecture[@name='TGL']/measurement")
            assert row is not None and op not in found
            lat = sorted({prefix + ("<=" if e.get(attr+"_is_upper_bound") else "") + e.get(attr)
                         for e in row.findall("latency") for prefix, attr in
                         (("", "cycles"), ("addr", "cycles_addr"), ("mem", "cycles_mem")) if e.get(attr)})
            found[op] = (form, row.get("uops"), row.get("ports"), "/".join(lat),
                         row.get("TP_loop"), row.get("TP_unrolled"), "https://"+node.get("url"))
        node.clear()
    assert found.keys() == FORMS.keys(), FORMS.keys() - found.keys()
    w = csv.writer(sys.stdout, lineterminator="\n")
    w.writerow(["form", "uops", "ports", "latency", "loop_cpi", "unrolled_cpi", "url"])
    w.writerows(found[key] for key in sorted(found))


def loops(dis):
    code = []
    labels = {}
    for addr, line in re.findall(r"^([0-9a-f]+):\s+(\S.*)$", dis, re.M):
        line = line.split("#")[0].strip()
        labels[addr] = len(code)
        code.append(line)
        branch = re.match(r"jne\s+0x([0-9a-f]+) ", line)
        if not branch or branch[1] not in labels:
            continue
        start = branch[1]
        if len(code) - labels[start] > 100:
            continue
        body = code[labels[start]:]
        ops = Counter(row.split()[0] for row in body)
        if ops["vmulps"] == ops["vaddps"] == 8 and ops["vshuff64x2"] == 4:
            kind = "qk"
        elif ops["vmulps"] == ops["vaddps"] == 16 and ops["vbroadcastss"] == 8:
            kind = "value"
        else:
            continue
        assert not set(ops) - set(FORMS) - {"add", "sub", "cmp", "jne"}
        assert all("[" not in row.split(",")[0] for row in body)
        yield kind, start, ops, ".intel_syntax noprefix\n.Lbody:\n" + "\n".join(body[:-1]) + "\njne .Lbody\n"


def audit(dis):
    writer = csv.writer(sys.stdout, lineterminator="\n")
    writer.writerow(["loop", "address", "insns", "mca_uops", "mca_cycles", "mca_block", "instructions"])
    seen = set()
    for kind, addr, ops, asm in loops(dis):
        count = 500
        report = subprocess.check_output(["llvm-mca", "-mtriple=x86_64", "-mcpu=tigerlake",
            f"-iterations={count}"], input=asm, text=True)
        def get(k):
            return float(re.search(r"^"+k+r":\s+([\d.]+)", report, re.M)[1])
        assert get("Instructions") == sum(ops.values()) * count
        writer.writerow([kind, addr, sum(ops.values()), get("Total uOps") / count,
            get("Total Cycles") / count, get("Block RThroughput"),
            " ".join(f"{k}={v}" for k,v in sorted(ops.items()))])
        seen.add(kind)
    assert seen == {"qk", "value"}


if __name__ == "__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    path = Path(sys.argv[1])
    if path.suffix == ".xml":
        measured(path)
    else:
        audit(path.read_text())

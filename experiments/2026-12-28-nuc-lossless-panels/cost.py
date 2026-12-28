"""Separate steady-state decoder cost from the measured matrix size."""
import csv
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-28-nuc-3b-25"))
import linked

EFI = "034fefac788be38c09c65710205faa9d2c0ae83681a52890febf079976e6e6a5"
XML = "e5e702caaf04c4fc1f75192a9bbe4d8554b3e174f7933a14d124cc33ca677ab3"
FORMS = ("VPERMB (ZMM, ZMM, M512)", "VPERMB (ZMM, K, ZMM, ZMM)", "VPSRLD (ZMM, K, ZMM, I8)")


def forms(xml):
    import forms as subset
    assert hashlib.sha256(xml.read_bytes()).hexdigest() == XML
    subset.forms = lambda: FORMS
    subset.get(xml)


def convert(plain, variant):
    if variant == "raw":
        return plain
    # zmm12 stores the expansion indices. zmm13 and zmm14 are LUTs.
    # rsi holds the scale pointer. Mask and table setup left outside loop.
    assert not re.search(r"\b(?:rsi|zmm1[234]|k[12])\b", plain)
    load = "vmovups zmm27, zmmword ptr [rcx + 0x100]"
    decode = ["vpermb zmm27, zmm12, zmmword ptr [rsi]"]
    if variant == "A":
        decode += ["vpsrld zmm27 {k1}, zmm27, 4", "vpermb zmm27 {k2}, zmm27, zmm13"]
    else:
        assert variant == "B"
        decode += ["vpermb zmm27 {k1}, zmm27, zmm13", "vpermb zmm27 {k2}, zmm27, zmm14"]
    # Same number of prefetches at +3 groups, inside the 256-byte code plane.
    for old, new in [
        (load, "\n".join(decode)),
        ("[rcx + 0x3c0]", "[rcx + 0x300]"),
        (" + 0x100]", " + 0xc0]"),
        ("add rcx, 0x140", "add rsi, 56\nadd rcx, 0x100"),
    ]:
        assert plain.count(old) == 1, old
        plain = plain.replace(old, new)
    return plain


def measure(source):
    result = json.loads(subprocess.check_output(
        ["llvm-mca", "-mtriple=x86_64", "-mcpu=tigerlake", "-iterations=200", "-json"],
        input=source, text=True))
    region, = result["CodeRegions"]
    info = region["InstructionInfoView"]["InstructionList"]
    view = region["SummaryView"]
    assert view["Iterations"] == 200 and "[rsp" not in source and "[rbp" not in source
    return dict(instructions=len(info), uops=view["TotaluOps"]//200,
                rt=round(view["BlockRThroughput"], 3), cycles=view["TotalCycles"]/200)


def screen(efi, folder):
    assert hashlib.sha256(efi.read_bytes()).hexdigest() == EFI
    folder.mkdir(exist_ok=True, parents=True)
    ins = linked.mca.disassemble(efi)
    loops = linked.loops(ins, swap=True)
    floors = {x["name"]:x for x in csv.DictReader((HERE.parent/"2026-12-28-nuc-3b-25/floors.csv").open())}
    for n in (1,2):
        name = f"zwordpf{n}"
        start, end = loops[name][:2]
        code = [" ".join(x.split()) for _, x, _ in linked.mca.path_asm(ins, [(start, end)])]
        raw = ".intel_syntax noprefix\n.Lloop:\n" + "\n".join(code) + "\n"
        row = floors[name]
        for variant in ("raw","A","B"):
            src = convert(raw, variant)
            (folder/f"{name}-{variant}.s").write_text(src)
            m = measure(src)
            p0 = int(row["restricted"]) + int(variant=="A")
            p5 = src.count("vpermb ")
            floor = max(p0,p5,(p0+p5+int(row["flexible"]))/2,int(row["loads"])/2)
            if variant=="raw":
                base = m["cycles"]
            delta = (m["cycles"]/base-1)*100
            yield dict(width=n,kind=variant,**m,p0_only=p0,p5_only=p5,p05=row["flexible"],
                       floor=floor,delta_pct=round(delta,4),
                       passes=int(delta<=1 and p0==int(row["restricted"])))


if __name__=="__main__":
    if not __debug__:
        raise SystemExit("enable assertions")
    if len(sys.argv)==2:
        forms(Path(sys.argv[1]))
    else:
        rows = list(screen(*map(Path,sys.argv[1:])))
        writer = csv.DictWriter(sys.stdout,fieldnames=rows[0],lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)

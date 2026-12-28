"""Find the generated integer-dot loops in the final PE image and check their instruction mix."""
from collections import Counter
import csv
from hashlib import sha256
from pathlib import Path
import re
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/"2026-12-27-nuc-ports"))
import mca


def loops(ins, *, triple=False, swap=False):
    # The inner loop is the only backwards branch in these generated blocks.
    dots = {a for a, (s, _) in ins.items() if s.startswith(("vpdpbusd","vpdpwssd"))}
    found = {}
    for stop, (end, _) in ins.items():
        match = re.match(r"^jne\s+0x([0-9a-f]+)", end)
        if match is None:
            continue
        start = int(match[1], 16)
        if not 0 < stop-start <= 2048 or not any(start <= a < stop for a in dots):
            continue
        body = list(mca.path_asm(ins, [(start, stop)]))
        code = [s for _, s, _ in body]
        if code[-2].split()[0] != "dec" or any(s.startswith(("j","call","ret")) for s in code[:-1]):
            continue
        counts = Counter(s.split()[0] for s in code)
        v = "z" if any("zmm" in s for s in code) else "y"
        lanes = 16 if v == "z" else 8
        op = "vpdpwssd" if counts["vpdpwssd"] else "vpdpbusd"
        kind = "word" if op == "vpdpwssd" else "byte"
        n = counts[op] // 16
        pf = "pf" if counts["prefetcht0"] else ""
        kind = "swap" if counts["vpshufb"] else kind
        name = v+kind+pf+str(n)
        assert start % 32 == 0 and (n in (1, 2, 4) or (triple or swap) and name in ("zwordpf3","zswappf3")) and name not in found
        assert counts["vpdpwssd"]+counts["vpdpbusd"] == counts[op] == 16*n
        assert all(counts[key] == n for key in ("vcvtdq2ps","vpsubd","vaddps"))
        assert counts["vmulps"] == 2*n and counts["vmovups"] == 5
        if kind=="swap":
            assert swap and op=="vpdpwssd" and v=="z" and pf
            assert counts["vpshufb"]==4 and counts["vpandd"]==16
            assert not counts["vpsrlw"] and counts["vpsrad"]==n
        else:
            assert counts["vpandd"] == (12 if kind=="word" else 8)
            assert counts["vpsrlw"] == 4
        assert counts["vpxord"] == 4*n
        assert counts["vpbroadcastd"] == (8*n if kind=="byte" else 0)
        assert sum(f"{{1to{lanes}}}" in s for s in code) == n*(10 if kind=="byte" else 18)
        assert counts["prefetcht0"] == (3 if pf else 0)
        assert not any("[rsp" in s or "vfm" in s or re.match(r"vpdp(?:wssd|busd)s",s) for s in code)
        for addr,s,_ in body:
            if s.startswith(op):
                dots.remove(addr)
        found[name] = (start, stop, lanes, n, counts)
    expected={name+str(n) for name in ("yword","ybyte","zword","zbyte","zwordpf","zbytepf")
              for n in (1,2,4)}
    if triple or swap:
        expected.add("zwordpf3")
    if swap:
        expected.update(f"zswappf{n}" for n in (1,2,3,4))
    assert not dots and expected==set(found), (len(dots),found.keys())
    return found


def check(efi, folder, *, triple=False, swap=False):
    if not __debug__:
        raise ValueError("enable assertions")
    digest = sha256(efi.read_bytes()).hexdigest()
    ins = mca.disassemble(efi)
    folder.mkdir(parents=True, exist_ok=True)
    rows = []
    for name, (start, stop, lanes, n, counts) in sorted(loops(ins, triple=triple, swap=swap).items()):
        raw = mca.metrics(name, ins, [(start, stop)], folder)
        # LLVM may flag prefetch hints as mayStore, never allow real writes.
        with (folder/(name+".csv")).open() as f:
            writes = [i for i in csv.DictReader(f) if i["store"]=="1"]
        assert all(i["instruction"].startswith("prefetcht0") for i in writes)
        assert not any(re.match(r"\w+\s+\w*word ptr \[", s) for _,s,_ in mca.path_asm(ins,[(start,stop)]))
        rows.append(dict(name=name, start=hex(start), end=hex(stop),
                         instructions=raw["instructions"], bytes=raw["bytes"], uops=raw["uops"],
                         loads=raw["load"], prefetch=counts["prefetcht0"], vnni=16*n,
                         ands=counts["vpandd"], broadcast=counts["vpbroadcastd"],
                         rt=raw["block_rt"], cycles=raw["cycles"],
                         cycles_per_8=round(8*raw["cycles"]/lanes,3),
                         dispatch5=raw["dispatch5_cycles"],
                         **{key:raw[key] for key in (f"p{i}" for i in range(10))}))
    with (folder/"linked.csv").open("w") as f:
        writer = csv.DictWriter(f, fieldnames=rows[0].keys(),lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)
    print(digest, len(rows), "inner loops, no spills or FMA")
    for r in rows:
        print(r["name"],r["uops"],r["cycles_per_8"])


if __name__ == "__main__":
    import argparse
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("efi",type=Path)
    parser.add_argument("folder",type=Path)
    parser.add_argument("--triple",action="store_true")
    parser.add_argument("--swap",action="store_true")
    a=parser.parse_args()
    check(a.efi,a.folder,triple=a.triple,swap=a.swap)

"""Match the remaining scalar forms. Compare measurement and schedule models.

Input from mca.py. No assumed branch fusion. Register-zero XOR uses the
same-register entry. Empty measured ports mean zero executed uops only
where explicitly reported, not zero front-end demand or free control flow.
"""
from collections import Counter
import csv
from pathlib import Path
import sys

from port_bounds import HERE, floor, footprint


def scalar(inst, length):
    op, args = inst.split(maxsplit=1)
    if op in ("je", "jne", "jae", "jmp"):
        branch = {"je": "JZ", "jne": "JNZ", "jae": "JNB", "jmp": "JMP"}[op]
        assert length in (2, 5 if op == "jmp" else 6)
        return branch + (" (Rel8)" if length == 2 else " (Rel32)")
    if op in ("cmp", "add"):
        a, b = args.split(", ")
        assert a.startswith("r")
        if b.startswith("0x"):
            assert (int(b, 16) < 128) == (length == 4)
            return op.upper() + (" (R64, I8)" if length == 4 else " (R64, I32)")
        assert length == 3 and b.startswith("r")
        return {"cmp": "CMP_39", "add": "ADD_01"}[op] + " (R64, R64)"
    if op == "lea":
        # Two GPRs, or base-less 2*index with a zero disp32 in this EFI.
        assert (length == 8 and "[2*" in args) or (length == 4 and " + " in args)
        return ("LEA_B_I" if length == 4 else "LEA_IS_D32") + " (R64)"
    if op == "xor":
        a, b = args.split(", ")
        assert a == b
        return "XOR_31 (R32, R32)"
    if op in ("mov", "sub"):
        assert "dword ptr [" in args
        return op.upper() + " (R32, M32)"
    return {"inc": "INC (R64)", "dec": "DEC (R64)", "neg": "NEG (R32)"}[op]


def analyze(source, tables):
    with (HERE/"tgl.csv").open() as f:
        data = {r["form"]: r for r in csv.DictReader(f)}
    with (source/"summary.csv").open() as f:
        summary = list(csv.DictReader(f))
    forms = {}
    yield ("name", "mca_uops", "tgl_executed", "tgl_retire_slots", "retire_div5", "bytes_div16",
           "p0156_eligible", "p06_eligible", "p15_scalar", "no_fusion_floor", "binding_set",
           "dispatch_5", "dispatch_6")
    for row in summary:
        k = row["name"]
        path = source/(k+".csv")
        ports, vectors = footprint(path, data)
        with path.open() as f:
            control = Counter(scalar(r["instruction"], int(r["bytes"]))
                              for r in csv.DictReader(f) if not r["instruction"].startswith("v"))
        forms[k] = control
        for tag, count in control.items():
            e = data[tag]
            ops = 0
            for term in e["ports"].split("+") if e["ports"] else ():
                n, allowed = term.split("*p")
                ports[allowed] += int(n)*count
                ops += int(n)
            assert ops == int(e["uops"]), e
        executed = sum(ports.values())
        all_ops = vectors + control
        assert all_ops.total() == int(row["instructions"])
        assert executed == sum(n*int(data[t]["uops"]) for t, n in all_ops.items())
        slots = sum(n*int(data[t]["retire_slots"]) for t, n in all_ops.items())
        cost, group = floor(ports)
        yield (k, row["uops"], executed, slots, slots/5, int(row["bytes"])/16,
               ports["0156"], ports["06"], control["LEA_IS_D32 (R64)"], round(cost, 4), group,
               row["dispatch5_cycles"], row["cycles"])
    w = csv.writer(tables, lineterminator="\n")
    w.writerow(["form", "TGL uops", "TGL ports", "latency_or_addr", "loop_cpi", "unrolled_cpi", *forms])
    for tag in sorted(set().union(*forms.values())):
        d = data[tag]
        w.writerow([tag, d["uops"], d["ports"], d["latency_or_addr_cycles"], d["loop_cpi"],
                    d["unrolled_cpi"], *(forms[k][tag] for k in forms)])


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    src, dst = map(Path, sys.argv[1:])
    with (dst/"scalar_counts.csv").open("w", newline="") as tables, \
            (dst/"supply.csv").open("w", newline="") as summary:
        csv.writer(summary, lineterminator="\n").writerows(analyze(src, tables))

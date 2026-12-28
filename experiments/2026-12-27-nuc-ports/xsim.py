"""Second schedule model, using pinned uiCA and exact linked encodings.

extract: Python 3 + llvm-objdump. simulate: the Python used to build XED.
No PE loader, network upload or execution of any extracted bytes.
"""
import argparse
import csv
from contextlib import redirect_stdout
import gc
import hashlib
import io
import json
from pathlib import Path
import random
import re
import subprocess
import sys

HERE = Path(__file__).resolve().parent
DATA = HERE/"final"
REVISION = "6ebeeab0f8705cae4b17a9362f9c65ef91f5cc44"
SOURCE = "e5e702caaf04c4fc1f75192a9bbe4d8554b3e174f7933a14d124cc33ca677ab3"


def digest(b):
    return hashlib.sha256(b).hexdigest()


def read(path):
    with path.open() as f:
        return list(csv.DictReader(f))


def extract(efi, folder):
    data = json.loads((DATA/"paths.json").read_text())
    assert digest(efi.read_bytes()) == data["sha256"]
    asm = subprocess.check_output(["llvm-objdump", "-d", "--x86-asm-syntax=intel", str(efi)], text=True)
    ops = {int(m[1], 16): bytes.fromhex(m[2]) for m in
           re.finditer(r"^([0-9a-f]+):\s+((?:[a-f0-9]{2} )*[a-f0-9]{2})\s", asm, re.M)}
    folder.mkdir(exist_ok=True, parents=True)
    loops = (DATA/"loops.s").read_text()
    rows = []
    for r in read(DATA/"summary.csv"):
        k = r["name"]
        addresses = []
        for first, last in data["loops"][k]:
            a = int(first, 16)
            while a <= int(last, 16):
                addresses.append(a)
                a += len(ops[a])
            assert addresses[-1] == int(last, 16)
        body = loops.split(f"# LLVM-MCA-BEGIN {k}\n")[1].split("# LLVM-MCA-END")[0]
        assert addresses == [int(h, 16) for h in re.findall(r"# ([0-9a-f]+)\n", body)]
        raw = b"".join(ops[a] for a in addresses)
        assert len(raw) == int(r["bytes"]) and len(addresses) == int(r["instructions"])
        if not k.startswith("stock"):
            assert addresses[-1] + len(ops[addresses[-1]]) - addresses[0] == len(raw)
            assert ops[addresses[-1]][:2] == b"\x0f\x85"  # near JNE
            assert int.from_bytes(raw[-4:], "little", signed=True) == -len(raw)
        rows.append((k, addresses[0] % 64, len(raw), len(addresses), digest(raw), raw.hex()))
    assert len(rows) == 23
    with (folder/"manifest.csv").open("w", newline="") as f:
        w = csv.writer(f, lineterminator="\n")
        w.writerow(("name", "offset", "bytes", "instructions", "sha256", "encoding_hex"))
        w.writerows(rows)
    print("linked paths", len(rows), "bytes", sum(r[2] for r in rows))


def port_usage(folder):
    """Read the per-iteration totals in the pinned version's text format."""
    yield ("name", "issued", "executed", *(f"p{i}" for i in range(10)))
    for row in read(DATA/"linked.csv"):
        k = row["name"]
        details = (folder/(k+".txt")).read_text()
        header, *_, total = [line.split("│") for line in details.splitlines() if line.startswith("│")]
        assert [header[4][9*i:9*i+8].strip() for i in range(10)] == [f"Port {i}" for i in range(10)]
        assert len(total[4]) == 89
        usage = [float(total[4][9*i:9*i+8].strip() or "0") for i in range(10)]
        issued, executed = map(float, total[2:4])
        assert abs(sum(usage)-executed) < 0.06
        yield (k, issued, executed, *usage)


def run_sim(tool, folder, *, expected_names=None):
    assert digest((tool.parent/"ref/instructions.xml").read_bytes()) == SOURCE
    assert subprocess.check_output(["git", "-C", str(tool), "rev-parse", "HEAD"], text=True).strip() == REVISION
    sys.path.insert(0, str(tool.resolve()))
    import uiCA
    import xed
    from instrData import TGL_data
    cfg = uiCA.MicroArchConfigs["TGL"]
    assert (cfg.issueWidth, cfg.DSBWidth) == (5, 6)

    def evaluate(code, offset, simple):
        # Each run starts with the same scheduler seed and no prior state.
        random.seed(0)
        t = io.StringIO()
        with redirect_stdout(t):
            tp = uiCA.runSimulation(code, cfg, offset, "diff", False, False, simple,
                                    100, 500, printDetails=not simple)
        assert tp > 0
        return round(tp, 3), t.getvalue()

    yield ("name", "linearized", "offset", "predicted", "simple_front_end", "at0", "at16",
           "at32", "at48", "bottleneck", "dsb", "issue", "port_limit", "dependency_limit")
    folder.mkdir(parents=True, exist_ok=True)
    rows = read(DATA/"linked.csv")
    if expected_names is None:
        assert len(rows) == 23
        assert all(re.fullmatch("[a-z]+[124]", r["name"]) for r in rows)
    else:
        assert len(rows) == len(expected_names) and {r["name"] for r in rows} == expected_names
    for row in rows:
        k = row["name"]
        offset = int(row["offset"])
        raw = bytes.fromhex(row["encoding_hex"])
        assert digest(raw) == row["sha256"] and len(raw) == int(row["bytes"])
        code = xed.disasHex(row["encoding_hex"], chip=cfg.XEDName)
        assert len(code) == int(row["instructions"])
        assert b"".join(bytes.fromhex(i["opcode"]) for i in code) == raw
        decoded = uiCA.getInstructions(code, cfg, TGL_data, offset)
        assert len(decoded) == len(code) and decoded[-1].isBranchInstr
        assert not any(isinstance(i, uiCA.UnknownInstr) for i in decoded)
        normal, details = evaluate(code, offset, False)
        (folder/(k+".txt")).write_text(details)
        simple, _ = evaluate(code, offset, True)
        shifts = [normal if o == offset else evaluate(code, o, False)[0] for o in (0, 16, 32, 48)]
        reason = re.search(r"^Bottlenecks?: (.+)$", details, re.M)
        limits = dict(re.findall(r"^  - ([a-zA-Z]+): ([0-9.]+)$", details, re.M))
        assert reason and "Issue" in limits and "Ports" in limits
        yield (k, int(k.startswith("stock")), offset, normal, simple, *shifts, reason[1],
               *(limits.get(label, "") for label in ("DSB", "Issue", "Ports", "Dependencies")))
        gc.collect()


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["extract", "simulate", "ports"])
    parser.add_argument("path", type=Path, help="EFI to extract, local uiCA for simulate, or scratch for ports")
    parser.add_argument("scratch", type=Path, nargs="?")
    parser.add_argument("--data", type=Path, default=DATA, help="analysis directory for this exact EFI")
    args = parser.parse_args()
    DATA = args.data
    if args.action == "ports":
        if args.scratch is not None:
            parser.error("ports only needs the simulation output directory")
        csv.writer(sys.stdout, lineterminator="\n").writerows(port_usage(args.path))
    elif args.scratch is None:
        parser.error("extract and simulate require a scratch directory")
    elif args.action == "extract":
        extract(args.path, args.scratch)
    else:
        w = csv.writer(sys.stdout, lineterminator="\n")
        for item in run_sim(args.path, args.scratch):
            w.writerow(item)
            sys.stdout.flush()

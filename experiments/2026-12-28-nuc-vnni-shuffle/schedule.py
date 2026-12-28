"""Extract the eight exact linked 16-row loops for an independent TGL simulation."""
import csv
import re
import subprocess
import sys
from pathlib import Path

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/"2026-12-27-nuc-ports"))
import xsim

NAMES={f"z{op}pf{k}" for op in ("word","swap") for k in range(1,5)}
MANIFEST="7c6d9d4a12d602b63b1c1d5e3bf11f2ac8144aa693991e41fec4879e6138a031"
DIGEST="034fefac788be38c09c65710205faa9d2c0ae83681a52890febf079976e6e6a5"


def extract(efi,folder):
    sys.path.insert(0,str(HERE.parent/"2026-12-28-nuc-3b-25"))
    import linked
    assert xsim.digest(efi.read_bytes())==DIGEST
    ins=linked.mca.disassemble(efi)
    loops=linked.loops(ins,swap=True)
    raw=subprocess.check_output(["llvm-objdump","-d","--x86-asm-syntax=intel",str(efi)],text=True)
    ops={int(m[1],16):bytes.fromhex(m[2]) for m in re.finditer(
            r"^([0-9a-f]+):\s+((?:[a-f0-9]{2} )*[a-f0-9]{2})\s",raw,re.M)}
    folder.mkdir(exist_ok=True,parents=True)
    table={r["loop"]:r for r in xsim.read(HERE/"floors.csv")}
    assert set(table)==NAMES
    with (folder/"linked.csv").open("w",newline="") as stream:
        w=csv.writer(stream,lineterminator="\n")
        w.writerow(("name","offset","bytes","instructions","sha256","encoding_hex"))
        for name in sorted(NAMES):
            start,end=loops[name][:2]
            body=list(linked.mca.path_asm(ins,[(start,end)]))
            assert len(body)==int(table[name]["instructions"])
            code=b"".join(ops[a] for a,op,n in body)
            assert all(len(ops[a])==n for a,op,n in body)
            assert len(code)==end+len(ops[end])-start
            assert ops[end][:2]==b"\x0f\x85" and int.from_bytes(code[-4:],"little",signed=True)==-len(code)
            w.writerow((name,start%64,len(code),len(body),xsim.digest(code),code.hex()))


def simulate(tool,folder):
    # Width 1 may use the loop stream detector instead of the uop cache.
    for row in xsim.run_sim(tool,folder,expected_names=NAMES):
        if row[0]=="name":
            yield (*row,"lsd")
        else:
            details=(folder/(row[0]+".txt")).read_text()
            match=re.search(r"^  - LSD: ([0-9.]+)$",details,re.M)
            assert bool(row[10]) != bool(match)
            yield (*row,match[1] if match else "")


if __name__=="__main__":
    if not __debug__:
        raise SystemExit("enable assertions")
    action,source,output=sys.argv[1:]
    folder=Path(output)
    xsim.DATA=folder
    if action=="extract":
        extract(Path(source),folder)
        assert xsim.digest((folder/"linked.csv").read_bytes())==MANIFEST
    elif action=="simulate":
        folder.mkdir(exist_ok=True,parents=True)
        path=folder/"linked.csv"
        if not path.exists():
            with path.open("xb") as out:
                out.write((HERE/"schedule-code.csv").read_bytes())
        assert xsim.digest(path.read_bytes())==MANIFEST
        for name,rows in [("schedule",simulate(Path(source),folder)),
                          ("schedule-ports",xsim.port_usage(folder))]:
            with (folder/(name+".csv")).open("w",newline="") as out:
                writer=csv.writer(out,lineterminator="\n")
                for row in rows:
                    writer.writerow(row)
                    out.flush()
                    print(*row,flush=True)
    else:
        raise ValueError(action)

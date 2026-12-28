"""Replay the combined release checks independently of the NUC or VM."""
import csv
from pathlib import Path
import sys

from verify import EXPECTED, HERE, check, bx
from port_cost import demand, form
from collections import Counter
from gate_release import extra
from verify_release import verify_micro, verify_decoder, m


def micro(folder):
    verify_micro(folder, EXPECTED)
    check(folder/"guard.log", True)
    for cpu in bx.CPUS:
        raw = (folder/f"release-{cpu}.log").read_text().splitlines()
        replies = iter(row.split(" -> ", 1) for row in raw
                       if row.startswith(("ATTN", "ATTENTION ", "GLU", "SWIGLU ")))

        def replay(cmd, want=None):
            key, reply = next(replies)
            assert key == cmd and (want is None or want == reply), (key, cmd, reply)
            return reply

        extra(replay, cpu)
        assert next(replies, None) is None
    assert (folder/"wide2.s").read_bytes() == (HERE/"wide2.s").read_bytes()
    with (folder/"gate-loops.csv").open() as src:
        rows = list(csv.DictReader(src))
    assert [r["name"] for r in rows] == ["efi", "sse", "wide2"]
    for r in rows:
        asm = (folder/(r["name"]+".s")).read_text().splitlines()[2:]
        assert len(asm) == int(r["instructions"])
        assert not any(op.startswith(("call", "vfm", "vrcp", "rcp")) for op in asm)
    counts=Counter(form(r) for r in (folder/"wide2.s").read_text().splitlines() if r.startswith("v"))
    with (folder/"gate-forms.csv").open() as src:
        forms=list(csv.DictReader(src))
    assert len(forms)==len(counts)==17 and counts=={r["form"]:int(r["count"]) for r in forms}
    assert demand(forms)==dict(p0=62,p05=12,p5=4,p23=4,p49=2,p78=2)
    print("3 CPU profiles, GLU micro receipts, state, linked loops and 17 EVEX forms OK")


def decoder(folder):
    verify_decoder(folder)
    lines = m.lines((folder/"qemu-steps.log").read_text())
    modes = ["ref", "sse", "check-sse", "sse", "check-sse", "check-sse"]
    assert lines.count("ERROR swiglu") == 5*len(modes)
    assert [r.split()[1] for r in lines if r.startswith("SWIGLU ")] == modes
    calls = [list(map(int,r.split()[1:])) for r in lines if r.startswith("STATS ")]
    stats = [r for r in lines if r.startswith("GLUSTATS ")]
    assert len(stats) == 3*len(modes)
    reset = "GLUSTATS ref 0 0 0 0"
    count = 0
    for i, (mode, (offered, hits, _, _)) in enumerate(zip(modes, calls, strict=True)):
        assert stats[3*i] == stats[3*i+2] == reset
        _, actual, *fields = stats[3*i+1].split()
        rows, restored, compared, failed = map(int,fields)
        assert actual == mode and restored == failed == 0
        assert rows == (0 if mode=="ref" else 36*(59+offered-hits))
        assert compared == (11008*rows if mode=="check-sse" else 0)
        count += compared
    print("6 SwiGLU conditions and",count,"shadowed FP32 elements OK")


if __name__ == "__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    folder = Path(sys.argv[1]) if len(sys.argv)>1 else HERE/"vm"
    micro(folder)
    decoder(folder)

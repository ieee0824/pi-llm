"""Recheck the original VM criteria plus the new arithmetic and state telemetry."""
from pathlib import Path
import csv
import sys
from attention_board import HERE, STEPS, m
from vm import WIDE_SUCCESS
from bochs_check import CPUS, TGL
sys.path.insert(0, str(STEPS))  # both earlier studies have a verify_vm.py
import verify_vm
assert Path(verify_vm.__file__).resolve().parent == STEPS


def compare_loops(source, new, exclude):
    def rows(path):
        with path.open() as f:
            return [{k:v for k,v in r.items() if k not in exclude} for r in csv.DictReader(f)]
    a,b=rows(source),rows(new)
    assert a and a==b, new
    return len(b)


def verify_micro(folder,guard_string=WIDE_SUCCESS):
    for cpu in CPUS:
        raw=(folder/f"release-{cpu}.log").read_text().splitlines()
        assert raw.count("ATTNSTATS -> ATTNSTATS ref 0 0 0 0 0")==2
        for mode in ("ref","sse","zmm","soft","check-soft"):
            assert raw.count(f"ATTENTION {mode} -> ERROR attention")==1
        for bad in ("sse 00","ref 4097","check-soft 192","soft 128 1","bad 1"):
            assert raw.count("ATTNMICRO "+bad+" -> ERROR attention micro")==1
        for mode in ("ref","sse","zmm","soft"):
            wide=mode in ("zmm","soft")
            for n in ([17,192,4096] if cpu==TGL else [17]):
                cmd=f"ATTNMICRO {mode} {n}"
                row,=[r for r in raw if r.startswith(cmd+" -> ")]
                reply=row.split(" -> ")[1]
                if wide and cpu!=TGL:
                    assert reply=="ERROR attention micro"
                else:
                    fields=reply.split()
                    assert fields[:3]==cmd.split()
                    reps,ticks,checked,saves=map(int,fields[3:])
                    assert reps==(8191+n)//n and ticks>0 and checked==2*(1024+8*n)
                    assert saves==(reps+1 if wide else 0)
    lines=(folder/"guard.log").read_text().splitlines()
    assert lines[0].startswith("VM-only EFI ") and lines[1]=="CPU tigerlake EFI "+lines[0].split()[-1]
    assert lines.count("VSTATE -> VSTATE 1 0 1 0 231 231 228 2688")==3
    assert "VNNICHECK -> "+guard_string in lines and "ERROR" not in "\n".join(lines)
    assert lines[-2:]==["QUIT -> BYE","PASS"]
    assert compare_loops(HERE/"loops.csv",folder/"loops.csv",{"address"})==2
    assert compare_loops(HERE.parent/"2026-12-28-nuc-vnni-shuffle/linked.csv",
                         folder/"vnni-loops.csv",{"start","end"})==23
    print("3 CPU profiles, state, full exponential checks, 2 attention loops, 23 matrix loops OK")


def verify_decoder(folder):
    verify_vm.audit(folder)
    text=(folder/"qemu-steps.log").read_text()
    lines=m.lines(text)
    assert lines.count("ERROR attention")==36
    expected=["ref","check-sse","sse","check-sse","sse","check-sse"]
    assert [s.split()[1] for s in lines if s.startswith("ATTENTION ")]==expected
    calls=[list(map(int,s.split()[1:])) for s in lines if s.startswith("STATS ")]
    stats=[s for s in lines if s.startswith("ATTNSTATS ")]
    assert len(stats)==3*len(expected)
    total=0
    reset="ATTNSTATS ref 0 0 0 0 0"
    for i,(mode,(offered,hits,_,_)) in enumerate(zip(expected,calls,strict=True)):
        assert stats[3*i]==stats[3*i+2]==reset
        _,actual,*fields=stats[3*i+1].split()
        groups,keys,restored,checked,failed=map(int,fields)
        assert mode==actual and not restored and not failed
        if mode=="ref":
            assert groups==keys==0
        else:
            assert groups==(59+offered-hits)*72 and keys%72==0
            assert 1770+46*(offered-hits) <= keys//72 <= 1770+75*(offered-hits)
        assert checked==(1024*groups if mode=="check-sse" else 0)
        total+=checked
    print("All six requests and",total,"shadowed FP32 outputs OK")


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    folder=Path(sys.argv[1]) if len(sys.argv)>1 else HERE/"vm"
    verify_micro(folder)
    verify_decoder(folder)

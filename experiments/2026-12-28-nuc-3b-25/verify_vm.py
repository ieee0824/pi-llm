"""Recheck the UEFI functional logs without a model or VM."""
from pathlib import Path
import sys

from measure import PORTS,VNNI,K4,b,VNNI_OK
from bochs_check import CPUS,TGL


def audit(folder):
    if not __debug__:
        raise ValueError("enable assertions")
    for name in CPUS:
        lines=(folder/f"release-{name}.log").read_text().splitlines()
        assert lines[0]==f"CPU {name} EFI 877bddc5a01de98b84f20620367b9377a25f8c9ea129b3e5b8e564af071307ab"
        assert lines[-2:]==["QUIT -> BYE","PASS"]
        assert "POOLCHECK -> POOL OK" in lines
        assert f"MICROCHECK -> {b.CHECK}" in lines
        cap=7 if name=="broadwell_ult" else 231
        assert lines.count(f"VSTATE -> VSTATE 1 0 1 0 1 {cap} 4 832")==3
        expected=VNNI_OK if name==TGL else "ERROR vnni unavailable"
        assert f"VNNICHECK -> {expected}" in lines
        if name==TGL:
            for port in VNNI:
                prefix=f"MICRO {port} 2 hot"
                msg,=[s for s in lines if s.startswith(prefix+" -> "+prefix+" ")]
                ticks,panels,guards=map(int,msg.split()[-3:])
                assert ticks>0 and guards==33 and panels==(4096 if port.startswith("z") else 2048)
        else:
            assert "MICRO zword 1 hot -> ERROR micro vector" in lines
        print(name,expected)
    s=(folder/"qemu.log").read_text()
    assert s.count("NUC PASS")==3 and s.count("ERROR vnni unavailable")==1 and "FAIL" not in s
    s=(folder/"qemu3.log").read_text()
    assert s.count("NUC PASS")==1 and "FAIL" not in s and s.count("ERROR draft")==15
    assert f"LOADED {b.MODEL}" in s and s.count(f"KERNEL {K4}")==5
    assert [x for x in s.splitlines() if x.startswith("DRAFT ")] == [
        "DRAFT 1 100 single","DRAFT 1 35 head","DRAFT 1 35 prefer","DRAFT 1 35 blend","DRAFT 1 80"]
    reference=next(b.frames((PORTS/"revb/pool.log").read_text()))
    assert len(reference)==18 and list(b.frames(s))==[reference]*5
    assert s.count("exact=ok")==5
    stats=[list(map(int,line.split()[1:])) for line in s.splitlines() if line.startswith("STATS ")]
    assert len(stats)==5 and stats[0][:2]==[0,0]
    for i,(offered,accepted,jobs,fallbacks) in enumerate(stats):
        assert fallbacks==0 and (i==0 or 0<accepted<=offered<16-accepted)
        assert jobs==144*(18-accepted)+16-accepted
    print("QEMU 3 probe configurations and 5 policies, 80/80 top two, bits, bytes and EOS exact")
    print("proposed/accepted",[(a,b0) for a,b0,_,_ in stats])


if __name__=="__main__":
    audit(Path(sys.argv[1]) if len(sys.argv)>1 else Path(__file__).resolve().parent/"vm")

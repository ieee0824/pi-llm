"""Validate the saved guest runs without needing a model or a CPU emulator."""
from pathlib import Path
import sys
import step_board as s
from bochs_check import CPUS, TGL
from wide_state import check as wide


def audit(folder):
    if not __debug__:
        raise ValueError("enable assertions")
    digest=(folder/"sha256.txt").read_text().split()[0]
    assert len(bytes.fromhex(digest))==32
    for name in CPUS:
        lines=(folder/f"release-{name}.log").read_text().splitlines()
        assert lines[0]==f"CPU {name} EFI {digest}"
        assert lines[-2:]==["QUIT -> BYE","PASS"]
        assert "POOLCHECK -> POOL OK" in lines
        assert f"MICROCHECK -> {s.b.CHECK}" in lines
        cap=7 if name=="broadwell_ult" else 231
        assert lines.count(f"VSTATE -> VSTATE 1 0 1 0 1 {cap} 4 832")==3
        expected=s.CHECK if name==TGL else "ERROR vnni unavailable"
        assert f"VNNICHECK -> {expected}" in lines
        if name==TGL:
            for port,n in [*((p,2) for p in s.m.VNNI), (s.PORT,3),(s.TRIPLE,3),*((s.SWAP,k) for k in (1,2,3,4))]:
                prefix=f"MICRO {port} {n} hot"
                msg,=[line for line in lines if line.startswith(prefix+" -> "+prefix+" ")]
                ticks,panels,guards=map(int,msg.split()[-3:])
                assert ticks>0 and guards==33 and panels==(4096 if port.startswith("z") else 2048)
        else:
            assert "MICRO zword 1 hot -> ERROR micro vector" in lines
        print(name,expected)
    wide((folder/"wide.log").read_text(),swap=True)
    probe=(folder/"qemu-probe.log").read_text()
    assert probe.count("NUC PASS")==3 and probe.count("ERROR vnni unavailable")==1 and "FAIL" not in probe
    text=(folder/"qemu-steps.log").read_text()
    assert text.count("NUC PASS")==1 and "FAIL" not in text and text.count("ERROR draft")==36
    expected=["1:100:single","1:50:prefer","2:50:ind-0-1","3:50:ind-0-1-1",
              "2:50:dep-0-1","3:50:dep-0-1-1"]
    assert f"LOADED {s.b.MODEL}" in text and text.count(f"KERNEL {s.K4}")==len(expected)
    assert [x for x in text.splitlines() if x.startswith("DRAFT ")]==[
        "DRAFT "+name.replace(":"," ") for name in expected]
    reference=s.prompts("shadow")[2][1]
    assert list(s.b.frames(text))==[reference]*len(expected)
    assert text.count("exact=ok")==len(expected)
    messages=[line.split() for line in text.splitlines() if line.startswith("DRAFTCHECK ")]
    stats=[list(map(int,row.split()[1:])) for row in text.splitlines() if row.startswith("STATS ")]
    assert stats[0][:2]==[0,0]
    for mode,reply,(offered,hits,jobs,fallback) in zip(expected,messages,stats,strict=True):
        assert reply[1]==mode and fallback==0 and 0<=hits<=offered
        assert jobs==144*(18-hits)+16-hits
        n3,n4=(int(e.split("=")[1]) for e in reply[2:])
        n2=offered-2*n3-3*n4
        n1=15-hits-n2-n3-n4
        assert min(n1,n2,n3,n4)>=0
        if mode.startswith("3:"):
            assert n4
        elif mode.startswith("2:"):
            assert n3 and not n4
        else:
            assert not n3 and not n4
        print(mode, "offers and hits",offered,hits,"widths",n1,n2,n3,n4)
    print("QEMU probes and all 96 predictions, top two, bits, bytes and EOS verified")


if __name__=="__main__":
    audit(Path(sys.argv[1]) if len(sys.argv)>1 else s.HERE/"vm")

"""Run model-free Bochs checks against a complete, deployable image."""
import argparse
from pathlib import Path
import tempfile
from verify import WORK, bx
from release import extra as attention


def extra(ask, cpu):
    attention(ask,cpu)
    ask("GLUSTATS","GLUSTATS ref 0 0 0 0")
    for name in ("ref","sse","wide","check-wide","bad"):
        ask("SWIGLU "+name,"ERROR swiglu")
    for name in ("check-wide","sse 1","bad"):
        ask("GLUMICRO "+name,"ERROR glu micro")
    for mode in ("ref","sse","wide"):
        cmd=f"GLUMICRO {mode}"
        if mode=="wide" and cpu!=bx.TGL:
            ask(cmd,"ERROR glu micro")
            continue
        fields=ask(cmd).split()
        assert fields[:3]==["GLUMICRO",mode,"36"]
        ticks,count,restores=map(int,fields[3:])
        assert ticks>0 and count==407296 and restores==(37 if mode=="wide" else 0)
    ask("GLUSTATS","GLUSTATS ref 0 0 0 0")


if __name__=="__main__":
    p=argparse.ArgumentParser()
    p.add_argument("bochs",type=Path)
    p.add_argument("efi",type=Path)
    p.add_argument("cpu",choices=bx.CPUS)
    args=p.parse_args()
    WORK.mkdir(exist_ok=True,parents=True)
    with tempfile.TemporaryDirectory(dir=WORK,prefix="test-release-") as name:
        bx.exercise(args.bochs,args.efi,Path(name)/args.cpu,args.cpu,swap=True,extra=extra,timeout=300)

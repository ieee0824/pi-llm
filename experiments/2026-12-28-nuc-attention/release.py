"""Check the actual release image, including the new direct BSP diagnostic."""
import argparse
from pathlib import Path
import tempfile
from harness import WORK
from vm import bx


def extra(ask,cpu):
    ask("ATTNSTATS","ATTNSTATS ref 0 0 0 0 0")
    for mode in ("ref","sse","zmm","soft","check-soft"):
        ask("ATTENTION "+mode,"ERROR attention")  # no model/port selected
    for bad in ("sse 00","ref 4097","check-soft 192","soft 128 1","bad 1"):
        ask("ATTNMICRO "+bad,"ERROR attention micro")
    for mode in ("ref","sse","zmm","soft"):
        wide = mode in ("zmm","soft")
        for n in ([17,192,4096] if cpu==bx.TGL else [17]):
            cmd = f"ATTNMICRO {mode} {n}"
            if wide and cpu!=bx.TGL:
                ask(cmd,"ERROR attention micro")
                continue
            reply = ask(cmd).split()
            assert len(reply)==7 and reply[:3]==cmd.split()
            reps,ticks,checked,saves=map(int,reply[3:])
            assert reps==(8191+n)//n and ticks>0
            assert checked==2*(1024+8*n) and saves==(reps+1 if wide else 0)
    ask("ATTNSTATS","ATTNSTATS ref 0 0 0 0 0")


if __name__=="__main__":
    p=argparse.ArgumentParser()
    p.add_argument("bochs",type=Path)
    p.add_argument("efi",type=Path)
    p.add_argument("cpu",choices=bx.CPUS)
    args=p.parse_args()
    WORK.mkdir(exist_ok=True,parents=True)
    with tempfile.TemporaryDirectory(dir=WORK,prefix="test-release-") as name:
        bx.exercise(args.bochs,args.efi,Path(name)/args.cpu,args.cpu,swap=True,extra=extra,timeout=300)

"""Model-free checks and paired timings. No writes to the boot media."""
import argparse
from pathlib import Path
from statistics import median
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/"2026-12-29-nuc-igpu-generate"))
from four_board import connect, require
from four_run import STATE, numbers

SIZES = {"hot":(4096,33), "mid":(8192,6), "stream":(131072,128)}


def run(ask, ffn=False):
    ports=("zpair","ztable") if ffn else ("zswap","zvbmi")
    ask("VSTATE",STATE)
    ask("POOLCHECK","POOL OK")
    ask("VNNICHECK","VNNICHECK 72 61824")
    ask("PAIRCHECK","PAIRCHECK 27 23184")
    if ffn:
        ask("FFNCHECK","FFNCHECK 30 15792")
    ask("VSTATE",STATE)
    hz = median(numbers(ask("CLOCK"),"CLOCK",5))*50
    require(2.95e9<hz<3.05e9,"TSC")
    print("TSC", hz, "ports", *ports, flush=True)
    for width in ((2,) if ffn else (1,2,3,4)):
        for size,(count,saves) in SIZES.items():
            times = {port:[] for port in ports}
            for repeat in range(6):
                for port in ports[::1 if repeat%2==0 else -1]:
                    q=f"MICRO {port} {width} {size}"
                    reply=ask(q)
                    require(reply.startswith(q+" "),reply)
                    ticks,panels,restores=map(int,reply[len(q)+1:].split())
                    require(ticks>0 and (panels,restores)==(count,saves),reply)
                    times[port].append(ticks*2/panels)
            a,b=times.values()
            ratios = [(1-y/x)*100 for x,y in zip(a,b,strict=True)]
            print(width,size,"TSC/group",round(median(a),3),round(median(b),3),
                  "paired_saving_pct",round(median(ratios),3),
                  "range",round(min(ratios),3),round(max(ratios),3),"wins",
                  sum(d>0 for d in ratios),"/",len(ratios), flush=True)
    ask("VSTATE",STATE)


def replay(path,ffn=False):
    lines=iter(path.read_text().splitlines())
    def ask(cmd,expected=None):
        require(next(lines)=="> "+cmd,cmd)
        reply=next(lines)
        require(expected is None or reply==expected,(cmd,reply,expected))
        return reply
    require(next(lines)=="READY pillm-nuc/1","boot")
    ask("PING","PONG")
    ask("CAPS","RAM 1")
    ask("IGPU SESSION","SESSION id=0 max=24 ready=0")
    run(ask,ffn)
    ask("DETACH","DETACHED")
    require(next(lines,None) is None,"unexpected wire data")


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--live",action="store_true")
    p.add_argument("--ffn",action="store_true")
    p.add_argument("log",type=Path)
    args=p.parse_args()
    if args.live:
        with args.log.open("x") as log,connect(log) as b:
            require(not b.live,"CPU session only")
            run(b.ask,args.ffn)
    else:
        replay(args.log,args.ffn)

"""Four virtual CPUs, real Qwen4 matrix, state and cache kernels, no weights."""
import argparse
from pathlib import Path
import sys

HERE=Path(__file__).resolve().parent
sys.path[:0]=[str(HERE.parent/"2026-12-29-nuc-qwen-moe"),
              str(HERE.parent/"2026-12-28-nuc-3b-25")]
import bochs_q4
from bochs_check import TGL,exercise


def check(ask,cpu):
    wide=int(cpu==TGL)
    bochs_q4.check(ask,cpu)
    ask("Q4 SMP","Q4 SMP 2")
    ask("Q4 MODE","Q4 MODE base 1 0")
    ask("Q4 LAST","ERROR Q4 no stats")
    ask("Q4 PREFIX","Q4 PREFIX 0 0 0 0")
    ask("Q4 PREFIX ON","Q4 PREFIX 1 0 0 0")
    ask("Q4 PREFIX CLEAR","Q4 PREFIX 0 0 0 0")
    ask("Q4 PREFILL","Q4 PREFILL off 0 0")
    ask("Q4 PREFILL off","Q4 PREFILL off 0 0")
    for setting in ("pair2","reuse4","order4","pair8","off 2"):
        ask("Q4 PREFILL "+setting,"ERROR Q4 prefill")
    ask("Q4 PACKED","Q4 PACKED 0 0")
    ask("Q4 PACK","ERROR Q4 incomplete")
    ask("Q4 MODE pall 4 0","ERROR Q4 pack required")
    for err in ["MODE base 4 0","MODE rows 3 1","MODE experts 4 2","MODE bad 1 0",
                "TEST kv 4 2049","TEST kv 4","TEST kv 4 1 extra"]:
        ask("Q4 "+err,"ERROR Q4 config")
    ask("Q4 MODE experts 4 1","Q4 MODE experts 4 1")
    ask("Q4 MODE","Q4 MODE experts 4 1")
    tasks=[("rows",2,"rows"),("experts",4,"rows"),("experts",4,"17"),("experts",4,"0"),
           ("experts",4,"pages"),("fast",4,"activation"),("fast",4,"17")]
    if wide:
        tasks += [("pall",4,"pages"), ("pfast",4,"pages"), ("sfast",4,"pages"),
                  ("pfast",4,"prefill"), ("sfast",4,"prefill")]
    else:
        ask("Q4 TEST pall 4 pages","ERROR Q4 config")
        ask("Q4 TEST sfast 4 pages","ERROR Q4 config")
        ask("Q4 TEST pfast 4 prefill","ERROR Q4 config")
        ask("Q4 TEST sfast 4 prefill","ERROR Q4 config")
    for mode,n,what in tasks:
        cmd=f"Q4 TEST {mode} {n} {what}"
        line=ask(cmd)
        if n==2 and line=="ERROR Q4 test Q4 topology":
            # The firmware does not expose the sibling relationship.
            # Every four-CPU test below is still mandatory.
            print("no physical pairing in this firmware",flush=True)
            continue
        assert line.startswith(cmd+" "), line
        value,*fields=line[len(cmd)+1:].split()
        stats=dict(item.split("=") for item in fields)
        def vector(key):
            return list(map(int,stats[key][1:-1].split(",")))
        work=vector("work")
        assert len(set(vector("ids")))==4
        assert all(work[:n]) and not any(work[n:]) and int(stats["jobs"])>0
        assert vector("entered")==vector("restored")
        if wide:
            assert all(vector("entered")[:n]) and not any(vector("entered")[n:])
        else:
            assert not any(vector("entered"))
        if what=="rows":
            assert int(value)==296 and sum(work)==296
        elif what=="activation":
            assert int(value)==3084 and work==[1]*4 and int(stats["jobs"])==1
            assert vector("entered")==[3*wide]*4
        elif what=="prefill":
            assert int(value)==1536 and work==[16]*4 and int(stats["jobs"])==4
            assert vector("entered")==([12]*4 if mode=="pfast" else [16,12,12,12])
        elif what=="pages":
            expected=[20]*4 if mode in ("pall","pfast","sfast") else [134,132,132,130]
            assert int(value)==2568 and work==expected and int(stats["jobs"])==5
            assert not wide or min(vector("entered"))>2
        else:
            assert int(value)>0
    ask("Q4 STATUS",f"Q4 STATUS 1 {wide} 0 491 0 32897838496 1 0")


if __name__=="__main__":
    if not __debug__:
        raise RuntimeError("assertions disabled")
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("bochs",type=Path)
    p.add_argument("efi",type=Path)
    p.add_argument("out",type=Path)
    a=p.parse_args()
    for cpu in (TGL,"corei7_skylake_x"):
        exercise(a.bochs,a.efi,a.out/cpu,cpu,swap=True,extra=check,timeout=390)

"""Replay only causal proposal decisions. Printed times are fitted costs, not measurements."""
from dataclasses import dataclass
import csv
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
PORTS = HERE.parent/"2026-12-27-nuc-ports"
DEV = PORTS/"board/threshold/dev.csv"
TRACE = HERE.parent/"2026-12-27-nuc-coder-3b/board/A.log"
sys.path.insert(0,str(PORTS))
import ports_board as b

SKIP = 2**64-1
CUTOFFS = [10,20,30,35,40,50,60,70,80,90]
POLICIES = ["copy","head","prefer","blend"]
T1,T2 = 60.036726,81.897134


@dataclass(frozen=True)
class Choice:
    token: int
    copy: int
    head: int
    high: int
    blend: int
    weight: int

    def choose(self, rule, minimum):
        if rule=="single":
            return SKIP
        head = self.head if self.high>=minimum else SKIP
        if rule=="copy":
            return self.copy if self.copy!=SKIP else head
        if rule=="head":
            return head
        if rule=="prefer":
            return head if head!=SKIP else self.copy
        if rule=="blend":
            return self.blend if self.weight>=minimum else SKIP
        raise ValueError(rule)


def recorded(path, trace, count):
    raw = path.read_text()
    records = raw.removeprefix("REPLAY BEGIN\n").splitlines()
    assert raw.startswith("REPLAY BEGIN\n") and count > 0
    data = {i:[] for i in range(1,count+1)}
    finished = []
    for line in records:
        tag,*values = line.split()
        if tag=="REPLAY":
            assert line == records[-1] and values==["END",str(count),str(sum(map(len,data.values())))]
            break
        if tag=="EXACT":
            i,n = map(int,values)
            assert n==len(data[i])
            finished.append(i)
            continue
        assert tag=="CHOICE"
        i,j,*fields=map(int,values)
        assert i==len(finished)+1 and j==len(data[i])
        c = Choice(*fields)
        assert c.token<151665 and (c.copy==SKIP or c.copy<151643)
        for k,v in [(c.head,c.high),(c.blend,c.weight)]:
            assert (k==SKIP and v==0) or (k<151643 and v in CUTOFFS)
        data[i].append(c)
    else:
        raise ValueError("missing replay end")
    assert finished==list(data)
    for frame,seq in zip(b.frames(trace.read_text()), data.values(), strict=True):
        assert [int(x.split()[1]) for x in frame[1:-1]] == [x.token for x in seq]
    return data


def load(path=HERE/"choices.log"):
    data = recorded(path, TRACE, 10)
    with DEV.open() as f:
        check = [r for r in csv.DictReader(f) if int(r["port"].split(":")[1]) in CUTOFFS]
    assert len(check)==60
    for r in check:
        s = simulate(data[int(r["task"])],"copy",int(r["port"].split(":")[1]))
        assert (s[1],s[2]) == (int(r["proposed"]),int(r["hits"])), (r["task"],r["port"],s)
    return data


def simulate(seq,rule,minimum):
    i = single = pair = hits = 0
    while i < len(seq)-1:
        # Predict position i+1. A draft is allowed only if there is room
        # for i+2, even if position i+1 will subsequently turn out to be EOS.
        proposal_id = seq[i].choose(rule,minimum) if i+2 < 128 else SKIP
        if proposal_id==SKIP:
            single += 1
            i += 1
        else:
            pair += 1
            hit = int(proposal_id==seq[i+1].token)
            hits += hit
            i += 1+hit
    assert single+pair+hits==len(seq)-1
    return single,pair,hits


def strategies(t1=T1,t2=T2,data=None):
    if data is None:
        data = load()
    grid = [("single",100)]+[(policy,threshold) for policy in POLICIES for threshold in CUTOFFS]
    for policy,p in grid:
        groups = [simulate(seq,policy,p) for seq in data.values()]
        a,b,h = map(sum,zip(*groups))
        steps = a+b+h
        secs = (a*t1+b*t2)/1000
        draft = f"1:{p}"+(":"+policy if policy!="copy" else "")
        yield dict(draft=draft,continued=steps,single=a,double=b,hits=h,passes=a+b,
                   projected_s=round(secs,6),projected_pps=round(steps/secs,6))


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    rows = list(strategies(*map(float,sys.argv[1:])))
    writer=csv.DictWriter(sys.stdout,fieldnames=rows[0].keys(),lineterminator="\n")
    writer.writeheader()
    writer.writerows(rows)

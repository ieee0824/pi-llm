"""Hindsight cost bounds on development only. None of these policies is deployable."""
import sys

from decisions import T1,T2,load
from measure import csv_text


def opt(seq,t1,t2,mode):
    # States are already committed tokens. Only a verified hit can advance by two.
    n=len(seq)
    states=[(0.,0,0)]*n
    for i in reversed(range(n-1)):
        tail,one,pair=states[i+1]
        best=(tail+t1,one+1,pair)
        if i+2<n:
            choices={"copy": (seq[i].copy,),
                     "head": (seq[i].head,),
                     "either": (seq[i].copy,seq[i].head,seq[i].blend),
                     "perfect": (seq[i+1].token,)}[mode]
            if seq[i+1].token in choices and seq[i+1].token<151643:
                tail,one,pair=states[i+2]
                best=min(best,(tail+t2,one,pair+1))
        states[i]=best
    return states[0]


def table(t1=T1,t2=T2):
    data=load()
    steps=sum(len(s)-1 for s in data.values())
    for name in ("copy","head","either","perfect"):
        ms,a,b=map(sum,zip(*(opt(seq,t1,t2,name) for seq in data.values())))
        assert steps==a+2*b and abs(ms-(a*t1+b*t2))<0.001
        yield dict(assumption=name,single_ms=round(t1,5),double_ms=round(t2,5),
                   continued=steps,single=a,double=b,seconds=round(ms/1000,6),
                   upper_pps=round(1000*steps/ms,6))


if __name__=="__main__":
    print(csv_text(table(*map(float,sys.argv[1:]))),end="")

"""Interpolated Witten-Bell, storing only contexts queried by the test."""
from context_data import cases,save,readrows,long_cases
from collections import Counter
from math import log
rows=readrows()
groups=dict(cases(rows))
groups.update(long_cases())
tables=[{} for _ in range(8)]
for g in groups.values():
    for ctx,_,_ in g:
        h=[1]+ctx
        for k in range(1,min(7,len(h))+1):
            tables[k].setdefault(tuple(h[-k:]),Counter())
unigram=Counter()
for row in rows[256:]:
    for i in range(1,len(row)):
        t=row[i]
        if t==0:break
        unigram[t]+=1
        for k in range(1,min(7,i)+1):
            c=tables[k].get(tuple(row[i-k:i]))
            if c is None:break
            c[t]+=1
den=sum(unigram.values())+.1*8192
top=unigram.most_common(1)[0][0]
for tab in tables:
    for k,c in tab.items():
        tab[k]=(c,sum(c.values()),len(c))
print('targets',sum(unigram.values()))
modes={}
def scores(ctx,y,z):
    h=[1]+ctx
    levels=[]; candidates={top}
    def prob(t):
        p=(unigram[t]+.1)/den
        for c,n,u in levels:
            p=(c[t]+u*p)/(n+u)
        return p
    result=[]
    for k in range(1,8):
        if k<=len(h):
            c,n,u=tables[k][tuple(h[-k:])]
            if n:
                levels.append((c,n,u))
                candidates.update(c)
        if k in (1,3,7):
            if z:
                result.append(log(prob(y)/prob(z)))
            else:
                key=(min(k,len(h)),tuple(h[-k:]))
                if key not in modes:
                    modes[key]=max(candidates,key=lambda t:(prob(t),-t))
                hit=y==modes[key]
                result.append([-log(prob(y)),int(hit)])
    return result

def run():
    results=[{} for _ in range(3)]
    for name,g in groups.items():
        vals=list(zip(*(scores(*ex) for ex in g)))
        for res,v in zip(results,vals):res[name]=v
        print(name,len(g),flush=True)
    for n,res in zip([2,4,8],results):save(str(n)+'gram',res)
if __name__=='__main__':run()

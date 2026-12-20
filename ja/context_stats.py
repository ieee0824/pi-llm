"""Produce paired estimates on the same target positions. No MLX required."""
from context_data import out
import json,csv,math,statistics
from pathlib import Path
mean=statistics.mean
pub=Path('ja/context')
pub.mkdir(exist_ok=True)
names=['2gram','4gram','8gram','transformer','wm','merged']
def load(tag):
    result=json.loads((out/(tag+'.json')).read_text())
    if not tag.endswith('gram'):
        result.update(json.loads((out/(tag+'_long.json')).read_text()))
    assert len(result)==26
    return result
def stats(values,block):
    means=[mean(values[i:i+block]) for i in range(0,len(values),block)]
    avg=mean(means)
    width=1.96*statistics.stdev(means)/math.sqrt(len(means))
    return [avg,avg-width,avg+width]
def diff(x,y):
    return [a[0]-b[0] for a,b in zip(x,y,strict=True)]
def main():
    metrics={};rows=[];paired=[]
    data={tag:load(tag) for tag in names}
    for tag,d in data.items():
        s=metrics[tag]={}
        for name,v in d.items():
            if isinstance(v[0],list):
                nll=mean(t[0] for t in v)
                acc=100*mean(int(t[1]) for t in v)
                s[name]=dict(n=len(v),nll=nll,accuracy=acc,ppl=math.exp(nll))
                rows.append([tag,name,len(v),nll,math.exp(nll),acc,None,None])
            else:
                block=4 if name.startswith('bind') else 2
                hits=[100*((x>0)+.5*(x==0)) for x in v]
                accuracy,lo,hi=stats(hits,block)
                s[name]=dict(n=len(v),accuracy=accuracy,margin=mean(v),ci=[lo,hi])
                rows.append([tag,name,len(v),None,None,accuracy,lo,hi])
        for key in ['last1','last3','last7','last15','last31','swap7','swap31','shuffle7','long7','long111','swap55']:
            ref='long55' if key.startswith('long') else 'long111' if key=='swap55' else 'last55'
            changes=diff(d[key],d[ref])
            block=8 if len(changes)==2048 else 1
            if key in ('swap7','swap31'):
                changes=[(x+y)/2 for x,y in zip(changes[:1024],changes[1024:])]
            avg,lo,hi=stats(changes,block)
            paired.append([tag,key,ref,avg,lo,hi,100*math.expm1(avg)])
            s[key].update(delta=avg,interval=[lo,hi],pct=100*math.expm1(avg))
    for tag in ('transformer','wm','merged'):
        for other in ('2gram','4gram','8gram','transformer'):
            if tag==other:continue
            avg,lo,hi=stats(diff(data[tag]['last55'],data[other]['last55']),8)
            paired.append(['last55',tag,other,avg,lo,hi,100*math.expm1(avg)])
    for path,head,values in [('scores','model,test,n,nll,ppl,accuracy_pct,acc_lo,acc_hi',rows),('deltas','model_or_test,A,B,NLL_A_minus_B,lo,hi,PPL_change_pct',paired)]:
        with (pub/(path+'.csv')).open('w') as f:
            w=csv.writer(f);w.writerow(head.split(','));w.writerows(values)
    (pub/'summary.json').write_text(json.dumps(metrics,indent=2))
    for tag,s in metrics.items():
        print(tag,'NLL',*[round(s['last'+str(k)]['nll'],4) for k in [1,3,7,15,31,55]],'acc',round(s['last55']['accuracy'],2))
        print('long',*[round(s[k]['nll'],4) for k in ['long7','long55','long111','swap55']])
        print('choice',*[round(s[k]['accuracy'],2) for k in s if k.startswith(('bind','echo','name'))])
if __name__=='__main__':main()

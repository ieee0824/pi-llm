"""Recompute byte-weighted projections. The archive size is measured separately."""
import json
from pathlib import Path
from statistics import median
import sys
HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/"2026-12-29-nuc-qwen4-lossless"))
import archive as a

def totals(folder,prefix):
    dev,confirm=[json.loads((folder/(prefix+tag+'.json')).read_text()) for tag in
                 ['development','confirmation']]
    conditions = {5:'Q4_K',4:'IQ4_NL',3:'Q8_0'}
    typ={k:0 for k in conditions}
    for line in (HERE.parent/'2026-12-29-nuc-qwen-moe'/'header.log').read_text().splitlines():
        fields=line.split()
        for k,label in conditions.items():
            if fields[0]==label:typ[k]=int(fields[2])
    estimate=0
    print(prefix or 'edges')
    for k,label in conditions.items():
        training=dev['totals'][label]['bytes']
        selected=min(training,key=training.get)
        new=confirm['totals'][label]
        rows=[f for f in confirm['frames'] if f['kind']==k]
        rates=[]
        for m,size in new['bytes'].items():
            group=[r for r in rows if r['mode']==m]
            a.require(sum(r['stored'] for r in group)==size and
                      sum(r['length'] for r in group)==new['raw'],'frame totals')
            if m==selected:rates=[100*(1-r['stored']/r['length']) for r in group]
        base=new['bytes']['base']
        gain=base-new['bytes'][selected]
        scaled=typ[k]*gain/new['raw']
        estimate+=scaled
        elapsed={m:sum(r['seconds'] for r in rows if r['mode']==m) for m in ('base',selected)}
        print(label,selected,'extra',gain,'range %.4f %.4f %.4f'%(min(rates),median(rates),max(rates)),
              'estimated %.0f'%scaled,'measured seconds %.3f %.3f'%(elapsed['base'],elapsed[selected]))
    print('total estimate %.0f of %d (%.5f%%)'%(estimate,a.TOTAL,100*estimate/a.TOTAL))

if __name__=='__main__':
    for prefix in ('','meta-'):
        totals(Path(sys.argv[1]) if len(sys.argv)>1 else HERE,prefix)

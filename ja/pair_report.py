"""Paired differences for the same 128 Aozora windows, after quantization."""
import random,statistics
from pathlib import Path
def read(name):
    log=Path('build',name,'paired.log').read_text().splitlines()
    assert len(log)==129 and log[-1].startswith('total ')
    cases=[]
    for n,line in enumerate(log[:-1],1):
        i,hits,loss=line.split()
        assert int(i)==n
        cases.append((100*int(hits)/63,float(loss)/63))
    return cases
original,merged=read('hundred'),read('merged')
rng=random.Random(45)
for i,key in enumerate(['top1 (%)','NLL']):
    delta=[b[i]-a[i] for a,b in zip(original,merged)]
    boot=sorted(sum(rng.choices(delta,k=128))/128 for _ in range(5000))
    print(key,'100M %.6f 45M %.6f delta %+.6f window bootstrap 95%% [%.6f, %.6f]' % (
        statistics.mean(r[i] for r in original),statistics.mean(r[i] for r in merged),
        statistics.mean(delta),boot[125],boot[4874]))

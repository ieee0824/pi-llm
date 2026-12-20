"""Same token counts, same two exchanges, opposite order. Test both together."""
from recurrent_wm import mx,RecurrentWM
from multi_data import test
from pathlib import Path
import csv
dest=Path('ja/recurrent')
def flipped(r):
    # Require two distinct swaps sharing one name, so their order matters.
    if len(set(r[6:10]))!=3:return None
    permuted=r[:6]+r[8:10]+r[6:8]+r[10:-1]
    colors=dict(zip(r[:6:2],r[1:6:2]))
    for a,b in [(r[8],r[9]),(r[6],r[7])]:
        colors[a],colors[b]=colors[b],colors[a]
    pair=permuted+[colors[r[-2]]]
    assert sorted(r[:-1])==sorted(pair[:-1]) and pair[-1]!=r[-1]
    return pair
pairs=[(r,flipped(r)) for r in test(3,2) if len(set(r[6:10]))==3]
rows=[r for pair in pairs for r in pair]
x=mx.array([r[:-1] for r in rows])
with (dest/'order.csv').open('w') as f:
    w=csv.writer(f,lineterminator='\n')
    w.writerow('seed condition pairs both_correct changed'.split())
    for seed in (41,42,43):
        m=RecurrentWM()
        m.load_weights(str(dest/f'wm_{seed}.safetensors'))
        z=m.matrices(x)
        for label,p in [('learned',None),('symmetric',.5),('forward',0.)]:
            y=mx.argmax(m.compose(x,z,order=p),axis=-1).tolist()
            ok=sum(a==r[-1] and b==s[-1] for a,b,(r,s) in zip(y[::2],y[1::2],pairs,strict=True))
            change=sum(a!=b for a,b in zip(y[::2],y[1::2]))
            w.writerow([seed,label,len(pairs),ok,change])
            print(seed,label,len(pairs),ok,change)

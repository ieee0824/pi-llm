"""Matched held-out targets and counterbalanced probes, in token space."""
from pathlib import Path
from hundred_codec import ids,encode
import json,random
out=Path('build/context')
def cases(rows):
    test=rows[:256]
    rng=random.Random(746)
    # Each position has 55 real predecessor tokens; no padding or EOS.
    natural=[(r[p-55:p],r[p]) for r in test for p in range(56,64)]
    assert all(min(x+[y])>=3 for x,y in natural)
    for k in [1,3,7,15,31,55]:
        yield 'last'+str(k),[(x[-k:],y,0) for x,y in natural]
    for k in (7,31):
        shifted=natural[1024:]+natural[:1024]
        yield 'swap'+str(k),[(z[:-k]+x[-k:],y,0) for (x,y),(z,_) in zip(natural,shifted)]
    yield 'shuffle7',[(rng.sample(x[:-7],48)+x[-7:],y,0) for x,y in natural]
    # Shared filler, same two choices. Swapping the answer makes a fixed
    # preference worth exactly 50%. Both people are queried in binding.
    v=ids()
    colors='赤青白黒緑黄紫金銀'
    names=['太郎','花子']
    for n in [0,8,24,40]:
        echo=[];binding=[]
        for r in test[:64]:
            a,b=rng.sample(colors,2)
            fill=r[1:1+n]
            for c,d in ((a,b),(b,a)):
                seq=encode('太郎の箱は'+c+'。')+fill+encode('太郎の箱は')
                echo.append((seq,v[c],v[d]))
                seq=encode('太郎の箱は'+c+'。花子の箱は'+d+'。')+fill
                for name,target,other in zip(names,(c,d),(d,c)):
                    binding.append((seq+encode(name+'の箱は'),v[target],v[other]))
        for task,group in [('echo',echo),('bind',binding)]:
            assert len({len(x) for x,y,z in group})==1
            yield task+str(n),group
def save(tag,res):
    (out/(tag+'.json')).write_text(json.dumps(res,allow_nan=False))
def readrows():
    return json.loads(Path('build/hundred/dataset.json').read_text())

def long_cases():
    """Separate extrapolation panel. One target every 112 tokens per book."""
    lookup=ids()
    examples=[]
    for book in json.loads(Path('ja/hundred/manifest.json').read_text()):
        if book['split']!='test':continue
        text=Path('build/hundred/books',book['id']+'.txt').read_text().replace('\n','')
        t=[];i=0
        while i<len(text):
            pair=lookup.get(text[i:i+2]) if i+1<len(text) else None
            t.append(pair or lookup.get(text[i],3))
            i+=2 if pair else 1
        for j in range(111,len(t),112):
            examples.append((t[j-111:j],t[j]))
    random.Random(111).shuffle(examples)
    n=len(examples)
    for k in (7,55,111):
        yield 'long'+str(k),[(x[-k:],y,0) for x,y in examples]
    yield 'swap55',[(examples[(i+n//2)%n][0][:-55]+x[-55:],y,0)
                    for i,(x,y) in enumerate(examples)]
    rng=random.Random(721)
    for n in [0,8,24,40,96]:
        items=[]
        for x,_ in examples[:96]:
            a,b=rng.sample(['太郎','一郎','次郎','三郎'],2)
            for first,alt in [(a,b),(b,a)]:
                h=encode('私の名前は「'+first+'」です。')+x[:n]+encode('私の名前は「')
                assert len(h)==12+n and h[4]==lookup[first]
                items.append((h,lookup[first],lookup[alt]))
        yield 'name'+str(n),items

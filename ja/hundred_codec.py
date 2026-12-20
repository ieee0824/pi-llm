"""Aozora vocabulary. Retain every character accepted by the 10M client."""
from collections import Counter
from pathlib import Path
from functools import lru_cache
import json, random, unicodedata
if __package__:
    from .ten_codec import encode_with
else:
    from ten_codec import encode_with
root=Path(__file__).parent
out=Path('build/hundred')

@lru_cache
def ids():
    return {s:i for i,s in enumerate(json.loads((root/'hundred/tokens.json').read_text()),3)}

def encode(text):
    seq=encode_with(unicodedata.normalize('NFC',text),ids())
    if not 1<=len(seq)<=80: raise ValueError('100M版の入力は1〜80トークンです。')
    return seq

def prepare():
    rng=random.Random(100)
    old=json.loads((root/'ten/tokens.json').read_text())
    sources=json.loads((out/'sources.json').read_text())
    train=[];test=[]
    for book in sources:
        text=(out/'books'/(book['id']+'.txt')).read_text().replace('\n','')
        # Limit domination by the longest books. Always keep whole titles apart.
        if book['split']=='train':
            start=rng.randrange(max(1,len(text)-80000+1))
            text=text[start:start+80000]
            book.update(start=start,used=len(text))
            train.append(text)
        else:test.append(text)
    assert len(test)>=3
    from ten_corpus import corpus
    synthetic=corpus()[256:4352]
    cnt=Counter(''.join(train))
    chars=list(dict.fromkeys(['□']+[c for c in old if len(c)==1]+[c for c,n in cnt.most_common() if n>=2]))[:4800]
    pairs=Counter()
    for s in train:
        pairs.update(s[i:i+2] for i in range(len(s)-1) if s[i] not in '。！？「」、' and s[i+1] not in '。！？「」、')
    keep=set(chars)
    vocab=chars+[s for s,n in pairs.most_common() if set(s)<=keep][:8189-len(chars)]
    lookup={s:i for i,s in enumerate(vocab,3)}
    assert len(lookup)==8189
    def tokens(s):
        row=[];i=0
        while i<len(s):
            pair=lookup.get(s[i:i+2]) if i+1<len(s) else None
            row.append(pair or lookup.get(s[i],3))
            i+=2 if pair else 1
        return row
    def windows(text):
        t=tokens(text)
        for i in range(0,len(t),63):
            yield t[i:i+63]
    val=[row for s in test for row in windows(s) if len(row)==63]
    rng.shuffle(val)
    rows=[row for s in train for row in windows(s)]
    stats=dict(books=len(train),held_out_books=len(test),characters=sum(map(len,train)),tokens=sum(map(len,rows)),
               unknown=sum(r.count(3) for r in rows),singles=len(chars),unique=len(set(t for r in rows for t in r)),windows=len(rows))
    rng.shuffle(rows)
    # End-of-window is learned only at sentence boundaries.
    def frame(row):
        end=[2] if vocab[row[-1]-3][-1] in '。！？」' else []
        return [1]+row+end+[0]*(64-len(row)-len(end))
    synth=[tokens(s)[:63] for s in synthetic]
    stats['rehearsal']=len(synth)
    rows+=synth
    rng.shuffle(rows)
    stats['steps']=(len(rows)+31)//32
    stats['repeat_padding']=(-len(rows))%32
    rows+=rows[:stats['repeat_padding']]
    for name,data in [('tokens',vocab),('dataset',[frame(r) for r in val[:256]+rows]),('data',stats),('manifest',sources)]:
        (out/(name+'.json')).write_text(json.dumps(data,ensure_ascii=False,indent=2 if name in ['data','manifest'] else None))
    print(stats)
if __name__=='__main__':prepare()

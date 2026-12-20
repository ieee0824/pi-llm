"""Greedy longest match with single-character fallback for the 10M vocabulary."""
from collections import Counter
from functools import lru_cache
from pathlib import Path
import json
import unicodedata

ROOT = Path(__file__).parent
LIMIT = 6

def encode_with(text, ids):
    result = []
    i = 0
    while i < len(text):
        for n in range(min(LIMIT, len(text)-i),0,-1):
            token_id = ids.get(text[i:i+n])
            if token_id is not None:
                result.append(token_id)
                i += n
                break
        else:
            raise ValueError(f"語彙にない文字 {text[i]!r}")
    return result

@lru_cache
def ids():
    return {s:i for i,s in enumerate(json.loads((ROOT/'ten/tokens.json').read_text()),3)}

def encode(text):
    seq = encode_with(unicodedata.normalize('NFC',text),ids())
    if not 1 <= len(seq) <= 80:
        raise ValueError("10M版の入力は1〜80トークンです。")
    return seq

if __name__ == "__main__":
    from ten_corpus import corpus
    texts=corpus()
    out=Path("build/ten")
    out.mkdir(exist_ok=True,parents=True)
    chars=(ROOT/'wm/vocab.txt').read_text()
    chars+=''.join(sorted(set(''.join(texts[256:]))-set(chars)))
    vocab=list(chars)
    # Merge frequent adjacent tokens, keeping punctuation and story boundaries.
    pieces=Counter()
    import re
    for s in texts[256:]:
        pieces.update(re.findall(r'[^、。「」！？]+',s))
    chunks=[(list(s),freq) for s,freq in sorted(pieces.items())]
    known=set(vocab)
    while len(vocab)<4093:
        counts=Counter()
        for row,n in chunks:
            for a,b in zip(row,row[1:]):
                if len(a+b)<=LIMIT and a+b not in known:
                    counts[a+b]+=n
        chosen=[s for s,n in counts.most_common(min(128,4093-len(vocab))) if n>=4]
        if not chosen:break
        vocab.extend(chosen)
        known.update(chosen)
        for row,_ in chunks:
            i=0
            while i<len(row)-1:
                if row[i]+row[i+1] in known:
                    row[i:i+2]=[row[i]+row[i+1]]
                else:i+=1
    lookup={s:i for i,s in enumerate(vocab,3)}
    rows=[encode_with(s,lookup) for s in texts]
    print(len(chars),len(vocab),sum(map(len,rows))/len(rows),max(map(len,rows)),sum(map(len,texts[256:])))
    (out/'tokens.json').write_text(json.dumps(vocab,ensure_ascii=False))
    (out/'rows.json').write_text(json.dumps(rows))

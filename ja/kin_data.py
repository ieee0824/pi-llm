"""Japanese relation facts. All persons/objects/locations share 12 state IDs."""
from pathlib import Path
import json,random
from itertools import product
out=Path('ja/kin')
out.mkdir(exist_ok=True)
words='太郎 花子 翔 葵 蓮 結衣 鍵 本 傘 台所 書斎 玄関'.split()
people,items,places=range(6),range(6,9),range(9,12)
OWNER,LOC,PARENT=12,13,14
rels=[OWNER,LOC,PARENT]
label={OWNER:'持ち主',LOC:'場所',PARENT:'親'}
held={tuple(sorted(pair)) for pair in [(6,0),(7,1),(8,2),(3,9),(4,10),(5,11),(0,1),(2,3),(4,5),(6,9),(7,10),(8,11)]}
def excluded(a,b):return tuple(sorted((a,b))) in held
def facts():
    for t,src,dst in [(OWNER,items,people),(LOC,range(9),places),(PARENT,people,people)]:
        for a,b in product(src,dst):
            if a!=b:yield (a,b,t)
def local():
    pools=[[],[],[],[]]
    for a,b,t in facts():
        for u,q in product(rels,range(12)):
            if any(excluded(x,y) for x,y in [(a,b),(a,q),(b,q)]):continue
            y=b if a==q and u==t else q
            pools[2*(a!=q)+(u!=t)].append([a,b,t,u,18,q,y])
    return pools
def text(row):
    a,b,t,u,_,q,y=row
    return dict(fact=describe(a,b,t),query=words[q]+'の'+label[u],update=words[y],ids=row)
def describe(a,b,t):
    return words[a]+'の'+label[t]+'は'+words[b]+'。'
if __name__=='__main__':
    with (out/'train.jsonl').open('w') as f:
        for pool in local():
            print(len(pool))
            for r in pool:f.write(json.dumps(text(r),ensure_ascii=False)+'\n')

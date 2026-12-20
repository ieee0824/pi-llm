"""Offline checks of the task and the saved predictions. No MLX required."""
from relation_data import dataset, O
import json
from collections import Counter
rows=dataset()
assert list(map(len,rows.values()))==[1728,192,576,192,96]
assert len({tuple(sorted((r[0],r[4]))) for r in rows['train']})==60
for k,rs in rows.items():
    for i,r in enumerate(rs):
        for offset in [1,2,4]:
            alt=rs[i^offset]
            assert {alt[-1],r[-1]}=={r[2],r[6]}
            diffs=[j for j in range(12) if alt[j]!=r[j]]
            assert diffs=={1:[10],2:[8],4:[2,6]}[offset]
        assert r[0]!=r[4] and r[2]!=r[6]
    # Any lookup based only on the suffix after both colour mentions
    # is perfectly balanced, even if one restricts it to the two candidates.
    last=Counter((tuple(sorted((r[2],r[6]))),tuple(r[7:12]),r[-1]) for r in rs)
    for ((a,b),key,_),n in last.items():
        assert last[(a,b),key,a]==last[(a,b),key,b]
    print(k,len(rs),'ok')
runs=0
for path in O.glob('*/*.json'):
    r=json.loads(path.read_text())
    for part,rs in rows.items():
        s=r[part]
        assert len(s['predictions'])==len(rs)==s['n']
        hits=[int(y==row[-1]) for y,row in zip(s['predictions'],rs)]
        assert sum(hits)==s['hits'] and sum(hits)/len(rs)==s['acc']
        assert sum(all(hits[i:i+16]) for i in range(0,len(rs),16))*16/len(rs)==s['all16']
        if path.parent.name in ('trace40','refine5'):
            assert len(s['generated_steps'])==len(rs) and all(len(p)==2 for p in s['generated_steps'])
    runs+=1
print('verified',runs,'runs')

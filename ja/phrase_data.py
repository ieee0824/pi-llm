"""Japanese micro-diary. No test (actor,time,place) triple occurs in training."""
import random
from pathlib import Path
out=Path('ja/phrase')
people='凛澪杏結葵楓'
times='朝昼夕夜'
acts=dict(森='鳥を眺め',海='貝を集め',山='星を見',庭='花を植え',家='本を調べ',浜='砂を固め')
places=''.join(acts)
styles=['日記','予定']
chars=['<pad>','<end>']+sorted(set(people+times+places+''.join(acts.values())+'の姉は。、がで次前（）日記予定たる：'))
ids={c:i for i,c in enumerate(chars)}
def encode(s):return [ids[c] for c in s]
def sample(r,split):
    while True:
        a,b,c,d=r.sample(people,4)
        subject,actor=r.choice([(a,b),(c,d)])
        i=r.randrange(4)
        step=r.choice([k for k in [-1,1] if 0<=i-k<4])
        when=times[i-step]+'の'+('次' if step==1 else '前')
        route=r.sample(places,4)
        place=route[i]
        fold=(people.index(actor)+i+places.index(place))%6
        if (fold==0)==(split=='test'):break
    style=r.randrange(2)
    prompt=f'{a}の姉は{b}。{c}の姉は{d}。'+ '、'.join(t+'は'+p for t,p in zip(times,route))+'。'+subject+'の姉の'+styles[style]+'（'+when+'）：'
    pieces=[(2,times[i]),(0,'、'),(1,actor),(0,'は'),(2,place),(0,'で'),(3,acts[place]),(0,'たる'[style]+'。')]
    answer=''.join(s for _,s in pieces)
    roles=[j for j,s in pieces for _ in s]+[0]
    return prompt,answer,roles

def dataset(split,n):
    rng=random.Random(dict(train=730,gate=731,test=732)[split])
    rows={}
    while len(rows)<n:
        p,y,t=sample(rng,split)
        rows[p]=(p,y,t)
    return list(rows.values())
N=len(sample(random.Random(0),'test')[0])
T=N+max(map(len,acts.values()))+8

"""Run one structured question through the shared model."""
from kin_model import KinWM,mx
from kin_data import words,label,out
import argparse
p=argparse.ArgumentParser()
p.add_argument('facts',nargs='+',help='主体:関係:対象')
p.add_argument('--ask',required=True,help='起点:関係:関係...')
p.add_argument('--seed',choices=(41,42,43),type=int,default=41)
args=p.parse_args()
ids={v:k for k,v in label.items()}
try:
    scene=[]
    for entry in args.facts:
        a,t,b=entry.split(':')
        if a==b:p.error('自己参照には対応していません')
        scene.append([words.index(a),words.index(b),ids[t]])
    start,*path=args.ask.split(':')
    if not path:p.error('関係を1個以上指定してください')
    q=[ids[t] for t in reversed(path)]+[words.index(start)]
except (ValueError,KeyError) as e:p.error(str(e))
model=KinWM()
model.load_weights(str(out/f'wm_{args.seed}.safetensors'))
result=model(mx.array([scene]),mx.array([q]))
print(args.ask,'→',words[mx.argmax(result,axis=-1).item()])

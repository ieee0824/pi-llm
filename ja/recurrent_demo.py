"""Single full-prompt call. Input: name=color ... --swap name,name ... --ask name"""
import argparse
from pathlib import Path
from recurrent_wm import mx,RecurrentWM
from relation_data import names,colors
p=argparse.ArgumentParser(description=__doc__)
p.add_argument('initial',nargs='+')
p.add_argument('--swap',nargs='*',default=[])
p.add_argument('--ask',required=True)
p.add_argument('--seed',type=int,choices=[41,42,43],default=41)
args=p.parse_args()
ids=[]
used=set()
for item in args.initial:
    a,sep,c=item.partition('=')
    if not sep or a not in names or a in used or c not in colors:p.error('名前または色を確認してください')
    used.add(a)
    ids.extend([names.index(a),12+colors.index(c)])
for item in args.swap:
    a,_,b=item.partition(',')
    if a not in used or b not in used or a==b:p.error('登場する別の2人を指定してください')
    ids.extend([names.index(a),names.index(b)])
if args.ask not in used:p.error('質問相手を確認してください')
ids.extend([18,names.index(args.ask)])
m=RecurrentWM()
m.load_weights(str(Path(__file__).with_name('recurrent')/f'wm_{args.seed}.safetensors'))
y=m(mx.array([ids]))[0]
guess=mx.argmax(y).item()
print(args.ask+'の箱は'+(colors[guess-12] if 12<=guess<18 else '判定不能')+'。')

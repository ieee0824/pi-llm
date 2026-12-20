"""Run A-D on a structured scene, using the same recurrence as the benchmark."""
import argparse,math
from mix4_eval import build,mx
from kin_data import words,label

def main():
    parser=argparse.ArgumentParser()
    parser.add_argument('facts',nargs='+',help='主体:関係:対象')
    parser.add_argument('--ask',required=True,help='起点:関係:関係…')
    parser.add_argument('--seed',type=int,choices=[41,42,43],default=41)
    args=parser.parse_args()
    rel={v:k for k,v in label.items()}
    try:
        scene=[]
        for f in args.facts:
            a,t,b=f.split(':')
            if a==b:parser.error('自己関係は対象外です')
            scene.append((words.index(a),words.index(b),rel[t]))
        start,*path=args.ask.split(':')
        if not path:parser.error('関係を指定してください')
        query=[rel[t] for t in reversed(path)]+[words.index(start)]
    except (KeyError,ValueError) as e:
        parser.error(str(e))
    model,ids,tables=build(args.seed,True)
    ix=mx.array([[ids[f] for f in scene]])
    for tag in 'ABCD':
        y=model.read(tables[tag][ix],mx.array([query]),mx.array([math.log(1999)/4,0.]))[0]
        print(tag,words[mx.argmax(y).item()])

if __name__=='__main__':main()

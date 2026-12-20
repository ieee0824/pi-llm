"""Run free character decoding or additional controls on the saved prompts."""
from phrase_eval import *

def setup(seed):
    models=[load(tag,seed) for tag in ['grammar','person3','time','lex']]
    router=json.loads((out/f'gate_{seed}_person3.json').read_text())
    return {'experts':models},mx.array([router[c] for c in chars])

def check(seed):
    ms,w=setup(seed)
    ms['large']=load('large3',seed)
    rows=list(map(json.loads,(out/f'generated_{seed}.jsonl').read_text().splitlines()))
    for key in ['large3','swap','reverse','large3_reverse']:
        prompts=[r['prompt'] for r in rows]
        if key=='swap':prompts=[p[6:12]+p[:6]+p[12:] for p in prompts]
        if key.endswith('reverse'):prompts=[p[:12]+'、'.join(p[12:27].split('、')[::-1])+p[27:] for p in prompts]
        for i in range(0,len(rows),120):
            ys=decode(ms,w,prompts[i:i+120],'large' if key.startswith('large3') else 'gate')
            for r,y in zip(rows[i:i+120],ys,strict=True):r[key]=y
        print(key,sum(r[key]==r['answer'] for r in rows))
    # Replace the time expert only, retaining the identical frozen router.
    for tag in ['time3','time_shift']:
        ms['experts'][2]=load(tag,seed)
        for key in ['new','new_reverse','new_random']:
            rng=random.Random(8003)
            prompts=[r['prompt'] for r in rows]
            if key=='new_reverse':prompts=[p[:12]+'、'.join(p[12:27].split('、')[::-1])+p[27:] for p in prompts]
            if key=='new_random':prompts=[p[:12]+'、'.join(rng.sample(p[12:27].split('、'),4))+p[27:] for p in prompts]
            for i in range(0,len(rows),120):
                ys=decode(ms,w,prompts[i:i+120],'gate')
                for r,y in zip(rows[i:i+120],ys,strict=True):r[key.replace("new",tag)]=y
            print(tag,key,sum(r[key.replace("new",tag)]==r['answer'] for r in rows))
    (out/f'generated_{seed}.jsonl').write_text(''.join(json.dumps(r,ensure_ascii=False)+'\n' for r in rows))

if __name__=='__main__':
    if sys.argv[1:2]==['--check']:check(41)
    else:
        p=sys.argv[1] if len(sys.argv)>1 else dataset('test',1)[0][0]
        if len(p)!=N or set(p)-set(chars):sys.exit('40文字の指定書式で入力してください。')
        ms,w=setup(41)
        ms['experts'][2]=load('time_shift',41)
        print(p+decode(ms,w,[p],'gate')[0])

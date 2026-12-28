"""Additional code prompts, never used for tuning or draft training."""
import hashlib
from itertools import product
import json
from pathlib import Path
import subprocess
import sys

from audit_ports import HERE, BSP, PREV, preflight
import holdout
from check_functions import verify

ROOT=HERE.parents[1]
TASKS=[
    ("syncpulse_719(n, p, d)", "番号0からn-1までの時刻に信号を読む。時刻をpで割った余りがd未満ならオン。オンの回数を返す。nは0以上、pは正、dは0以上p以下。"),
    ("paircost_824(a, b)", "A single ticket of kind A costs 7 and a single ticket of kind B costs 11. One matched pair of A and B costs 13. Return the minimum total price for exactly a tickets of A and b of B. Both counts are nonnegative."),
    ("voltage_936(raw)", "0以上1023以下の整数rawを0から3300ミリボルトの範囲に比例変換し、最も近い整数を返す。両端はそれぞれ0と3300に対応する。浮動小数点は使わない。"),
    ("weekdays_618(start, n)", "Days of the week are numbered from Monday 0 to Sunday 6. Count Monday through Friday in a run of n consecutive days starting at start, including that first day if n is positive. n is nonnegative."),
    ("sumgrid_427(w, h)", "幅w、高さhの長方形を1辺が1の正方形に分ける格子がある。外枠を含む全線分の長さの合計を求める。隣接するマスの共通の辺は1回だけ数える。wとhは正の整数。"),
    ("diffclock_572(h, m, t)", "On a 24-hour clock, the time is h hours and m minutes. Return the hour field after t minutes, taking midnight into account. The input time is valid and t can be negative."),
    ("streampos_863(i, k)", "先頭から0,1,2,...と番号を付けたデータをkバイトごとのブロックにまとめる。各ブロックの先頭に5バイトの識別子を追加し、末尾に2バイトの検査値を追加する。元のi番目のバイトの追加後の位置を0始まりで返す。iは0以上、kは正。"),
    ("bandcheck_379(x, a, b)", "Return how many integers in the closed interval from a to b have distance at most 3 from x. Values may be negative. Return 0 when a is greater than b."),
]


def questions(tasks=TASKS, *, english_first=False):
    original = list(preflight.tasks.questions())
    assert len(tasks) == 8
    for i, (sig, task) in enumerate(tasks):
        # Templates alternate Japanese/English. Leave the task ordering
        # unchanged when the additional set starts with English.
        j = i ^ int(english_first)
        old, text = preflight.tasks.TASKS[j]
        q = original[j]
        assert q.startswith("Write a Python 3 function ") == task.isascii()
        assert q.count(old) == q.count(text) == 1
        yield q.replace(old, sig).replace(text, task)


def tests(i):
    if i==1:
        for n,p in product(range(50),range(1,13)):
            for d in range(p+1):
                yield (n,p,d),sum(j%p<d for j in range(n))
    elif i==2:
        for a,b in product(range(36),repeat=2):
            yield (a,b),min(7*(a-k)+11*(b-k)+13*k for k in range(min(a,b)+1))
    elif i==3:
        for raw in range(1024):
            v,r=divmod(raw*3300,1023)
            yield (raw,),v+(2*r>1023)
    elif i==4:
        for start,n in product(range(7),range(112)):
            yield (start,n),sum((start+j)%7<5 for j in range(n))
    elif i==5:
        for w,h in product(range(1,29),repeat=2):
            yield (w,h),4*w*h-(w-1)*h-w*(h-1)
    elif i==6:
        for h,m,t in product(range(24),(0,1,17,58,59),(-4500,-1441,-60,-59,-1,0,1,59,60,1439,1440,6101)):
            yield (h,m,t),(h+divmod(m+t,60)[0])%24
    elif i==7:
        for k in range(1,25):
            p=5
            for j in range(180):
                if j and j%k==0:
                    p+=7
                yield (j,k),p
                p+=1
    elif i==8:
        for x,a,b in product(range(-8,9),repeat=3):
            yield (x,a,b),sum(abs(j-x)<=3 for j in range(a,b+1))
    else:
        raise ValueError(i)


def audit():
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    refs=["n//p*d+min(n%p,d)", "7*a+11*b-5*min(a,b)", "(3300*raw+511)//1023",
          "n//7*5+min(n%7,max(5-start,0))+max(0,n%7+start-7)", "w*(h+1)+h*(w+1)",
          "((60*h+m+t)//60)%24","i+5+7*(i//k)", "max(0,min(b,x+3)-max(a,x-3)+1)"]
    validate(sys.modules[__name__],refs,HERE/"inputs.json")


def validate(dataset, refs, path, *, exclude_first=False, other_sets=()):
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    for i,((sig,_),expr) in enumerate(zip(dataset.TASKS,refs,strict=True),1):
        passed=verify(i,f"def {sig}: return {expr}",True,dataset)
        assert passed[0]=="pass",(sig,passed)
        assert verify(i,f"def {sig}: return 0",True,dataset)[0]=="wrong"
        print(sig,passed[1])
    validate_inputs(dataset,path,exclude_first=exclude_first,other_sets=other_sets)


def validate_inputs(dataset, path, *, exclude_first=False, other_sets=()):
    """Check identities and tokenizer output, independently of the numeric grader."""
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    train=ROOT/"build/nuc/coder3b/train"
    raw=(train/"questions.json").read_bytes()
    assert hashlib.sha256(raw).hexdigest()=="c57e0a285e6c1d79b108df6a01db1dd9810204a3e50df8c4cf9b6546ed39ad85"
    seen=json.loads(raw)+preflight.questions("dev")+preflight.questions("confirm")+list(holdout.questions())
    seen+=preflight.audit.prompts("confirm")+list(preflight.tasks.functions.questions())
    if exclude_first:
        seen+=list(questions())
    for other in other_sets:
        seen+=list(other.questions())
    old="\n".join(seen)+(ROOT/"cmd/qwenpack/data.go").read_text()
    qs=list(dataset.questions())
    for (sig,_),q in zip(dataset.TASKS,qs,strict=True):
        assert sig.split("(")[0] not in old and q not in old
    payload=json.dumps([preflight.audit.PREFIX+q for q in qs],ensure_ascii=False).encode()
    cmd=["go","run","-p","1","-buildvcs=false",str(preflight.audit.LEGACY/"tokens.go")]
    ids=json.loads(subprocess.check_output(cmd,cwd=ROOT,input=payload))
    prior=json.loads((train/"inputs.json").read_text())
    assert len(prior)==321
    assert prior[1:]==json.loads(subprocess.check_output(cmd,cwd=ROOT,input=raw))
    for d in (PREV,preflight.PREV):
        for phase in json.loads((d/"inputs.json").read_text()).values():
            prior.extend(phase)
    prior+=json.loads((BSP/"inputs.json").read_text())
    if exclude_first:
        prior+=json.loads((HERE/"inputs.json").read_text())
    for other in other_sets:
        prior+=json.loads(other.INPUTS.read_text())
    assert not set(map(tuple,ids))&set(map(tuple,prior))
    assert len(ids)==len(set(map(tuple,ids)))==8
    assert all(len(seq)+192<=4096 for seq in ids)
    print("input lengths",[len(x) for x in ids],"prompt SHA-256",hashlib.sha256(payload).hexdigest())
    data=json.dumps(ids,separators=(",",":"))+"\n"
    if path.exists():
        assert data==path.read_text()
    else:
        with path.open("x") as f:
            f.write(data)


if __name__=="__main__":
    audit()

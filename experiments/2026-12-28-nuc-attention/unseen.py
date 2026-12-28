"""Final attention confirmation only. Never read during the development search."""
from itertools import product
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/"2026-12-28-nuc-3b-multistep"))
import reserve

INPUTS = HERE/"inputs.json"
TASKS = [
    ("shelfgap_958(n, w, g)", "幅nの棚に幅wの箱を横1列に並べる。隣り合う箱の間には幅g以上の隙間が必要で、両端に隙間は要らない。置ける箱の最大個数を返す。入力は整数、nとgは0以上でwは正。"),
    ("dialmove_137(a, b, p)", "A circular dial has p positions numbered from 0 to p-1. Return the signed number of steps with the smallest absolute value that takes the dial from a to b. A positive step increases the number by 1 modulo p. Prefer a positive result if tied. Both positions are valid and p is positive."),
    ("tollcap_456(n, r, s)", "有料道路をn区間利用した。最初の3区間までは1区間につきr円で、その後は1区間につきs円になる。合計額が1200円を超える場合は1200円だけ払う。支払額を返す。入力は0以上の整数。"),
    ("diagreach_847(w, h, x, y)", "A piece on an empty w by h board can move any positive distance along one diagonal, in any of the four directions. Return the number of different squares it can reach in one move from the valid, zero-based square (x, y). Do not count the starting square."),
    ("spreadtrim_981(a, b, c)", "3人の採点結果a、b、cから最高点を1個、最低点を1個除き、残った1個の点数を返す。同点があってもそれぞれ1個だけ取り除く。全て整数で負の値もある。"),
    ("tankloss_275(x, d, t)", "A tank starts with x units of water. Each minute it loses d units, or all remaining water if it holds less than d. At the end of every fifth minute, immediately after that loss, 1 unit is added. Return the level after t whole minutes. All inputs are integers with x and t nonnegative and d positive."),
    ("slotlast_384(a, b, t, g)", "時刻aから時刻bまで、時刻aを含めてg分おきに便が出る。時刻t以前に出る便のうち、最後の便の出発時刻を返す。該当する便がなければ-1を返す。全て整数で0以上、aはb以下、gは正。"),
    ("paperbuy_537(n, c, b)", "A single sheet costs c and a package of five sheets costs b. You may mix the two and buy extra sheets. Return the minimum cost of getting at least n sheets. All three inputs are nonnegative integers."),
]


def questions():
    return reserve.samples.questions(TASKS)


def tests(i):
    if i == 1:
        for n,w,g in product(range(36),range(1,12),range(9)):
            count = 0
            while (count+1)*w + count*g <= n:
                count += 1
            yield (n,w,g),count
    elif i == 2:
        for p in range(1,22):
            for a,b in product(range(p), repeat=2):
                moves = (d for d in range(-p,p+1) if (a+d)%p == b)
                yield (a,b,p),min(moves,key=lambda d:(abs(d),-d))
    elif i == 3:
        for n,r,s in product(range(21),range(0,550,43),range(0,450,37)):
            charge = sum(r if j<3 else s for j in range(n))
            yield (n,r,s),min(1200,charge)
    elif i == 4:
        for w,h in product(range(1,9),repeat=2):
            for x,y in product(range(w),range(h)):
                yield (w,h,x,y),sum(abs(x-u)==abs(y-v)>0 for u,v in product(range(w),range(h)))
    elif i == 5:
        for abc in product(range(-7,8),repeat=3):
            yield abc,sorted(abc)[1]
    elif i == 6:
        for x,d,t in product(range(22),range(1,7),range(26)):
            value=x
            for j in range(1,t+1):
                value=max(0,value-d)+int(j%5==0)
            yield (x,d,t),value
    elif i == 7:
        for a,b,t,g in product(range(5),range(4,13),range(17),range(1,7)):
            yield (a,b,t,g),max((x for x in range(a,b+1,g) if x<=t),default=-1)
    elif i == 8:
        for n,c,b in product(range(26),range(9),range(19)):
            yield (n,c,b),min(k*b+max(n-5*k,0)*c for k in range(n+1))
    else:
        raise ValueError(i)


if __name__ == "__main__":
    refs = [
        "(n+g)//(w+g)",
        "(b-a)%p if 2*((b-a)%p)<=p else (b-a)%p-p",
        "min(1200,min(n,3)*r+max(0,n-3)*s)",
        "min(x,y)+min(x,h-1-y)+min(w-1-x,y)+min(w-1-x,h-1-y)",
        "a+b+c-max(a,b,c)-min(a,b,c)",
        "max(int(t>0 and t%5==0),x-d*t+t//5)",
        "-1 if t<a else a+(min(b,t)-a)//g*g",
        "min(n*c,n//5*b+n%5*c,(n+4)//5*b)",
    ]
    reserve.samples.validate(sys.modules[__name__],refs,INPUTS,exclude_first=True,
        other_sets=(reserve.four_tasks,reserve.threshold_tasks,reserve.fresh,reserve))

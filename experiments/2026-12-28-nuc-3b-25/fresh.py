"""Frozen evaluation questions. Separate from every development or calibration input."""
from itertools import product
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path[:0] = [str(HERE.parent/"2026-12-28-nuc-guide-threshold"),
                 str(HERE.parent/"2026-12-27-nuc-ports")]
import threshold_tasks
import four_tasks
import samples

INPUTS = HERE/"inputs.json"
TASKS = [
    ("filterlife_138(n, k)", "浄水器の新品フィルター1個でちょうどkリットルを処理できる。新品を1個取り付けた状態から、合計nリットルを処理し終わるまでに必要な交換回数を返す。処理終了後は交換しない。nは0以上、kは正の整数。"),
    ("cargoport_861(b, g, r)", "Pack b blue, g green and r red parts into identical crates. Each crate holds at most 6 parts in total and at most 2 red parts. Colors may be mixed. Return the smallest number of crates needed. The counts are nonnegative integers."),
    ("mirrorline_421(x, left, right)", "数直線上の点xを、区間の両端leftとrightのちょうど中間を中心に反転する。反転した点が区間からはみ出すときは近い方の端点に置き換えて、最終的な座標を返す。leftはright以下。入力は負でもよい。"),
    ("hurdles_452(n, a, b)", "A hurdle is installed at every positive multiple of a or b up to and including position n. Return how many positions have a hurdle. Count a shared position only once. The integers a and b are positive and coprime, and n is nonnegative."),
    ("ovenbatch_274(n, k, t)", "パンを一度に最大k個ずつ焼く。1回の焼き時間はt分で、次の回との間に2分休む。同時に2回分を焼くことはできない。合計n個を焼き終えるまでの最短時間を分で返す。nは0以上、kとtは正。"),
    ("samplegap_344(lo, hi, p)", "Return the smallest integer x in the closed interval from lo to hi with x modulo 7 equal to p. Return -1 if there is none. All inputs are nonnegative and p is at most 6. The interval may be empty."),
    ("relaygain_694(start, target, up, down)", "初めの高さがstartで、毎朝upだけ登り、目標に届かなければ夜にdownだけ下がる。初めて高さtarget以上になるまでの朝の回数を返す。最初から届いていれば0を返す。すべて非負の整数でupはdownより大きい。"),
    ("ringtiles_182(w, h, k)", "A rectangular grid has w columns and h rows. Paint every cell in the outer k layers, including all cells if the layers meet. Return how many cells get painted, counting each cell once. Both dimensions are positive integers. k is a nonnegative integer."),
]


def questions():
    return samples.questions(TASKS)


def tests(i):
    if i == 1:
        for n,k in product(range(67),range(1,13)):
            yield (n,k), sum(j%k==0 for j in range(1,n))
    elif i == 2:
        for b,g,r in product(range(13),repeat=3):
            yield (b,g,r), next(c for c in range(b+g+r+1) if 2*c>=r and 6*c-r>=b+g)
    elif i == 3:
        for x,left,right in product(range(-10,11),range(-7,8),range(-7,8)):
            if left<=right:
                yield (x,left,right), min(range(left,right+1),key=lambda j: abs(j+x-left-right))
    elif i == 4:
        from math import gcd
        for n,a,b in product(range(61),range(1,11),range(1,11)):
            if gcd(a,b)==1:
                yield (n,a,b),sum(j%a==0 or j%b==0 for j in range(1,n+1))
    elif i == 5:
        for n,k,t in product(range(36),range(1,10),range(1,9)):
            minutes=0
            left=n
            while left>0:
                left-=k
                minutes+=t+(2 if left>0 else 0)
            yield (n,k,t),minutes
    elif i == 6:
        for lo,hi,p in product(range(24),range(24),range(7)):
            yield (lo,hi,p),next((j for j in range(lo,hi+1) if j%7==p),-1)
    elif i == 7:
        for start,target,up,down in product(range(6),range(21),range(1,9),range(8)):
            if up<=down:
                continue
            mornings=0
            x=start
            while x<target:
                x+=up
                mornings+=1
                if x<target:
                    x-=down
            yield (start,target,up,down),mornings
    elif i == 8:
        for w,h,k in product(range(1,15),range(1,15),range(10)):
            yield (w,h,k),sum(min(x,w-x-1,y,h-y-1)<k for x,y in product(range(w),range(h)))
    else:
        raise ValueError(i)


if __name__ == "__main__":
    refs = [
        "max(0,(n-1)//k)",
        "max((b+g+r+5)//6,(r+1)//2)",
        "max(left,min(right,right+left-x))",
        "n//a+n//b-n//(a*b)",
        "((n+k-1)//k)*(t+2)-2 if n else 0",
        "lo+(p-lo)%7 if lo+(p-lo)%7<=hi else -1",
        "0 if target<=start else 1+max(0,(target-start-down-1)//(up-down))",
        "w*h-max(0,w-2*k)*max(0,h-2*k)",
    ]
    samples.validate(sys.modules[__name__],refs,INPUTS,exclude_first=True,
                     other_sets=(four_tasks,threshold_tasks))

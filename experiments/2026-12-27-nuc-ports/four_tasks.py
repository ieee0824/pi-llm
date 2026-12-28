"""Independent code prompts for the additional scheduler × kernel comparison."""
from itertools import product
import sys

import samples

TASKS = [
    ("doorfee_301(adults, kids)", "Adult tickets cost 17 and kids' tickets cost 6 each. Subtract 9 from the total once for a group of five or more people. Return the group price. Both counts are nonnegative."),
    ("pagerows_468(i)", "一覧の各行には0から順に番号を付ける。最初のページは12行、それ以降は1ページ20行。0以上の行番号iが載るページの番号を返す。ページ番号は1から始まる。"),
    ("dialmove_793(a, b)", "A circular dial has marks 0 through 15, increasing clockwise. One step costs 2 clockwise and 3 counterclockwise. Return the minimum total cost to move from mark a to mark b."),
    ("powerfee_257(n)", "電気料金を返す。使用量nは0以上の整数。最初の6単位は1単位3円、次の10単位は1単位5円、16単位を超えた分は1単位8円。基本料はない。"),
    ("meetwin_531(a, b, c, d)", "Two meetings occupy minutes [a,b) and [c,d), with a <= b and c <= d. Return the number of minutes during which both meetings are in progress."),
    ("sockpairs_601(r, b)", "赤い靴下r枚、青い靴下b枚と、赤か青のどちらかとして使える靴下が1枚ある。同色2枚を1組として作れる最大の組数を返す。rとbは0以上。"),
    ("bounce_746(n, k)", "A bead starts at 0 on a line with integer points 0 through n. It moves one unit per step, first toward n, reversing at both ends without pausing. Return its position after k steps, for n positive and k nonnegative."),
    ("twoscores_842(a, b, c)", "整数の得点a,b,cのうち高いほうの2つを採用し、その平均の小数点以下を切り捨てて返す。同点も別々の得点として数える。各得点は0から100まで。"),
]
INPUTS = samples.HERE/"four_inputs.json"


def questions():
    return samples.questions(TASKS, english_first=True)


def tests(i):
    if i==1:
        for a,k in product(range(22),repeat=2):
            prices=[17]*a+[6]*k
            yield (a,k),sum(prices)-(9 if len(prices)>=5 else 0)
    elif i==2:
        page,last=1,11
        for x in range(801):
            if x>last:
                page+=1
                last+=20
            yield (x,),page
    elif i==3:
        for a,b in product(range(16),repeat=2):
            yield (a,b),min(abs(v)*(2 if v>0 else 3) for v in range(-16,17) if (a+v)%16==b)
    elif i==4:
        for n in range(256):
            yield (n,),sum(3 if x<=6 else 5 if x<=16 else 8 for x in range(1,n+1))
    elif i==5:
        spans=[(x,y) for x in range(-3,8) for y in range(x,8)]
        for (a,b),(c,d) in product(spans,repeat=2):
            yield (a,b,c,d),len(set(range(a,b)).intersection(range(c,d)))
    elif i==6:
        for r,b in product(range(32),repeat=2):
            yield (r,b),max((r+red)//2+(b+1-red)//2 for red in (0,1))
    elif i==7:
        for n in range(1,22):
            at,step=0,1
            for k in range(155):
                yield (n,k),at
                at+=step
                if at in (0,n):
                    step=-step
    elif i==8:
        for scores in product((0,1,2,3,24,49,50,51,76,97,98,99,100),repeat=3):
            yield scores,sum(sorted(scores)[1:])//2
    else:
        raise ValueError(i)


if __name__=="__main__":
    refs = ["17*adults+6*kids-9*(adults+kids>=5)", "1 if i<12 else 2+(i-12)//20",
            "min(2*((b-a)%16),3*((a-b)%16))", "3*n+2*max(0,n-6)+3*max(0,n-16)",
            "max(0,min(b,d)-max(a,c))", "r//2+b//2+min(1,r%2+b%2)",
            "n-abs(n-k%(2*n))", "(a+b+c-min(a,b,c))//2"]
    samples.validate(sys.modules[__name__],refs,INPUTS,exclude_first=True)

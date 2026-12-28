"""Additional confirmation prompts. Evaluation only, never proposal features."""
from itertools import product
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent / "2026-12-28-nuc-3b-25"))
import fresh
from fresh import samples, four_tasks, threshold_tasks

INPUTS = HERE / "inputs.json"
TASKS = [
    ("bannerpad_651(w, n)", "幅w文字の枠に長さnの見出しを中央寄せする。左右の空白数の差を最小にし、奇数個の空白が必要なら右を1つ多くする。左に入れる空白の個数を返す。wとnは整数で0以上、nはw以下。"),
    ("pricerise_804(old, new)", "Return the signed change in price as a whole percentage of the old price. Round down toward negative infinity. Both prices are whole numbers, old is positive and new is nonnegative."),
    ("cardrow_626(n, k)", "番号1からnの順にカードが並ぶ。前からk枚目と後ろからk枚目のカードの間にあるカードの枚数を返す。指定したカードは数えず、同じカードを指すなら0を返す。nは正の整数で、kは1以上n以下。"),
    ("racepoints_943(s, t, u)", "Three runners cover integer distances s, t, u. A runner is awarded 2 points for each opponent behind them and 1 for each opponent tied with them. Return the points of the first runner. All distances are nonnegative."),
    ("washdelay_309(a, b, t)", "洗濯機が2台あり、今からそれぞれa分後、b分後に空く。新しい洗濯物が今からt分後に届き、空いた機械を1台使う。到着してから洗い始めるまでの最短の待ち時間を分で返す。入力はすべて0以上の整数。"),
    ("stepbonus_213(n, d)", "A player receives d points for the first level, then d more than the previous level for each subsequent level. Return total points earned after finishing n levels. Both n and d are nonnegative integers."),
    ("pagefold_792(n, p)", "冊子の全ページに1からnまでの番号を振る。表紙に近い順に、1とn、2とn-1のように両端のページを組にする。ページpが何組目か、1始まりで返す。nは正の偶数でpは1以上n以下。"),
    ("keywait_563(x, y, k)", "Two counters have values x and y. In each second exactly one counter increases by 1, and you choose which. Return the minimum seconds to make both counters at least k. All inputs are nonnegative integers."),
]


def questions():
    return samples.questions(TASKS)


def tests(i):
    if i == 1:
        for w in range(55):
            for n in range(w+1):
                best = min(range(w-n+1), key=lambda l:abs(l-(w-n-l)))
                yield (w,n), best
    elif i == 2:
        from fractions import Fraction
        from math import floor
        for a,b in product(range(1,51),range(76)):
            yield (a,b), floor(Fraction(100*b,a)-100)
    elif i == 3:
        for n in range(1,70):
            for k in range(1,n+1):
                a,b = sorted((k,n+1-k))
                yield (n,k), len(range(a+1,b))
    elif i == 4:
        for s,t,u in product(range(14), repeat=3):
            yield (s,t,u), sum(2 if v<s else 1 if v==s else 0 for v in (t,u))
    elif i == 5:
        for a,b,t in product(range(16),repeat=3):
            yield (a,b,t),next(wait for wait in range(17) if t+wait>=a or t+wait>=b)
    elif i == 6:
        for n,d in product(range(70),range(18)):
            yield (n,d),sum(j*d for j in range(1,n+1))
    elif i == 7:
        for n in range(2,82,2):
            for p in range(1,n+1):
                yield (n,p),next(j for j in range(1,n//2+1) if p in (j,n+1-j))
    elif i == 8:
        for x,y,k in product(range(17),repeat=3):
            yield (x,y,k),len(range(x,k))+len(range(y,k))
    else:
        raise ValueError(i)


if __name__ == "__main__":
    refs = [
        "(w-n)//2",
        "(new-old)*100//old",
        "max(0,abs(n+1-2*k)-1)",
        "int(s>=t)+int(s>t)+int(s>=u)+int(s>u)",
        "max(0,min(a,b)-t)",
        "d*n*(n+1)//2",
        "min(p,n+1-p)",
        "max(0,k-x)+max(0,k-y)",
    ]
    samples.validate(sys.modules[__name__],refs,INPUTS,exclude_first=True,
                     other_sets=(four_tasks,threshold_tasks,fresh))

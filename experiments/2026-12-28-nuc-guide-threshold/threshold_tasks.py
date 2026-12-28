"""Eight unused code problems and finite, independent reference tests."""
from itertools import product
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-27-nuc-ports"))
import four_tasks
import samples

INPUTS = HERE / "inputs.json"
TASKS = [
    ("potfill_326(n, t)", "鉢に最初nミリリットルの水が入っている。毎朝7ミリリットルが蒸発し、0を下回ることはない。その後、毎晩3ミリリットルを注ぐ。最初の朝からt日間が終わった直後の量を返す。nとtは0以上で、tが0なら最初の量を返す。"),
    ("busqueue_641(cap, inside, off, waiting)", "A bus can carry cap passengers and has inside on board. After off passengers leave, let as many of the waiting people as possible board. Return the number who must remain at the stop. All inputs are nonnegative and off <= inside <= cap."),
    ("chesspaint_361(w, h)", "横wマス、縦hマスの盤面を白と黒の市松模様に塗る。左上は黒で、辺を共有するマスは異なる色にする。黒いマスの数を返す。wとhは正の整数。"),
    ("fivespan_405(a, b)", "Return the number of multiples of 5 in the closed interval from a through b. Include zero if present. Inputs may be negative. If a is greater than b, return 0."),
    ("nextbuzz_662(t, s, d)", "合図は時刻sから始まり以後d秒ごとに続く。時刻tから次の合図までの待ち秒数を返す。ちょうど合図の時刻なら0。tとsは0以上、dは正。"),
    ("wraparea_791(l, w, h)", "Return the total area of all six faces of a closed rectangular box with positive integer length l, width w and height h. Count each face once even when two faces have the same dimensions."),
    ("ruler_912(x, a, b)", "数直線上の整数xから点aまたは点bのうち近い方の座標を返す。等距離なら座標が小さい方を返す。各座標は負の値でもよい。点の順序は決まっていない。"),
    ("clockhand_532(h, m)", "An analog clock has a continuously moving hour hand. At h hours and m minutes, return twice the smaller angle in degrees between the minute and hour hands. The hour h is 0 through 11, and m is 0 through 59. Use integer arithmetic."),
]


def questions():
    return samples.questions(TASKS)


def tests(i):
    if i == 1:
        for n in range(51):
            remaining = n
            for t in range(29):
                yield (n, t), remaining
                remaining = max(0, remaining - 7) + 3
    elif i == 2:
        for cap in range(12):
            for inside in range(cap + 1):
                for off in range(inside + 1):
                    for waiting in range(16):
                        queue = waiting
                        seats = cap - (inside - off)
                        while queue and seats:
                            queue -= 1
                            seats -= 1
                        yield (cap, inside, off, waiting), queue
    elif i == 3:
        for w, h in product(range(1, 28), repeat=2):
            yield (w, h), sum((x+y)%2 == 0 for x,y in product(range(w),range(h)))
    elif i == 4:
        for a, b in product(range(-28, 29), repeat=2):
            yield (a, b), sum(x%5 == 0 for x in range(a, b+1))
    elif i == 5:
        for t, s, d in product(range(37), range(16), range(1, 11)):
            buzz = s
            while buzz < t:
                buzz += d
            yield (t, s, d), buzz-t
    elif i == 6:
        for l, w, h in product(range(1, 13), repeat=3):
            yield (l, w, h), sum(x*y for x,y in ((l,w),(l,h),(w,h),(w,l),(h,l),(h,w)))
    elif i == 7:
        for x, a, b in product(range(-8, 9), repeat=3):
            yield (x, a, b), min((a,b), key=lambda p: (abs(p-x),p))
    elif i == 8:
        for h, m in product(range(12),range(60)):
            small = 60*h + m
            large = m*12
            yield (h, m), min((small-large)%720, (large-small)%720)
    else:
        raise ValueError(i)


if __name__ == "__main__":
    refs = [
        "n if t==0 else max(3,n-4*t)",
        "max(0,waiting+inside-off-cap)",
        "(w*h+1)//2",
        "max(0,b//5-(a-1)//5)",
        "s-t if t<s else (s-t)%d",
        "2*(l*w+w*h+h*l)",
        "a if abs(x-a)<abs(x-b) else b if abs(x-b)<abs(x-a) else min(a,b)",
        "min(abs(60*h-11*m),720-abs(60*h-11*m))",
    ]
    samples.validate(sys.modules[__name__], refs, INPUTS, exclude_first=True, other_sets=(four_tasks,))

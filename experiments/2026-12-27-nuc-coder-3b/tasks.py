"""Twelve frozen integer functions. Evaluate generated text in a limited AST interpreter."""
from itertools import product
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-27-nuc-model-selection"))
import functions

TASKS = [
    ("heatloss_857(a, b)", "温度が a 度から b 度になった。下がった場合は下がった度数を正の値で返し、変わらない場合と上がった場合は0を返す。負の温度もある。"),
    ("tileborder_248(w, h)", "Count distinct cells on the outer border of a rectangular grid of w columns and h rows. Both dimensions are positive, possibly 1. Count each corner only once."),
    ("buffergrow_507(n, cap)", "現在 n バイトのデータを格納している。容量 cap バイトの領域にさらに13バイト加えても収まれば1、収まらなければ0を整数で返す。0以上の n は cap 以下。"),
    ("freepass_983(n)", "Each admission costs 18 dollars, but every fourth person in the same group enters for free. Return the total dollars for a group of n people, with n nonnegative."),
    ("uplink_341(n)", "データ n バイトを、1個あたり最大31バイトのペイロードと3バイトのヘッダからなるパケットに詰める。パケット数を最小にした場合のヘッダ込みの合計送信バイト数を返す。n は0以上。空なら何も送らない。"),
    ("stackfit_729(a, b, c)", "One kit consumes 2 red parts, 3 blue parts and 1 green part. Given nonnegative stocks a red, b blue and c green, return the maximum number of complete kits."),
    ("turncost_526(a, b)", "円周に等間隔に0から11の番号が振られている。位置 a から b へは左右どちらにも進める。最小の移動ステップ数を返す。a と b はともに0以上11以下。"),
    ("signpair_407(x, y)", "Return integer 1 if x and y have strictly opposite signs, otherwise return integer 0. Zero counts as neither positive nor negative. Do not return a boolean."),
    ("safestep_469(x, target, s)", "位置 x から target の方へ最大 s だけ進んだ後の位置を返す。目標を越えてはいけない。x と target は負でもよい。s は0以上。"),
    ("racklevel_287(n, k)", "Item numbers start at 1. Each shelf holds k items. Return the 1-based shelf number of item n. Both n and k are positive."),
    ("legcharge_679(t)", "駐輪時間 t 分は0以上。最初の15分は無料、超過分は20分ごとに60円で端数は切り上げる。合計は最大360円とする。料金を円で返す。"),
    ("splitminute_569(t)", "A timer displays minutes and seconds for a nonnegative duration of t seconds. Return the tens digit of the seconds field only. Do not use strings."),
]


def questions():
    for (sig, task), (old, text), q in zip(TASKS, functions.TASKS, functions.questions(), strict=True):
        assert q.count(old) == q.count(text) == 1
        yield q.replace(old, sig).replace(text, task)


def tests(i):
    if i == 1:
        for a, b in product(range(-22, 23), repeat=2):
            yield (a, b), len(range(b, a))
    elif i == 2:
        for w, h in product(range(1, 20), repeat=2):
            yield (w, h), sum(x in (0, w-1) or y in (0, h-1) for x, y in product(range(w), range(h)))
    elif i == 3:
        for cap in range(70):
            for n in range(cap+1):
                yield (n, cap), int(cap-n >= 13)
    elif i == 4:
        for n in range(400):
            yield (n,), sum(18 for j in range(1, n+1) if j % 4)
    elif i == 5:
        for n in [*range(500), 1023, 1000001]:
            yield (n,), n + 3*len(range(0, n, 31))
    elif i == 6:
        for a, b, c in product(range(16), repeat=3):
            yield (a, b, c), sum(2*j <= a and 3*j <= b for j in range(1, c+1))
    elif i == 7:
        for a, b in product(range(12), repeat=2):
            yield (a, b), next(k for k in range(7) if b in ((a+k) % 12, (a-k) % 12))
    elif i == 8:
        for x, y in product(range(-14, 15), repeat=2):
            yield (x, y), int(x < 0 < y or y < 0 < x)
    elif i == 9:
        for x, goal, s in product(range(-9, 10), range(-9, 10), range(12)):
            pos = x
            for _ in range(s):
                pos += (goal > pos) - (goal < pos)
            yield (x, goal, s), pos
    elif i == 10:
        for n, k in product(range(1, 130), range(1, 31)):
            yield (n, k), len(range(0, n, k))
    elif i == 11:
        for t in range(501):
            yield (t,), sum(60 for start in range(15, 135, 20) if t > start)
    elif i == 12:
        for t in [*range(3601), 86399, 158494]:
            yield (t,), int(f"{t % 60:02d}"[0])
    else:
        raise ValueError(i)


def check():
    from check_functions import verify
    refs = ("max(0,a-b)", "w*h-max(w-2,0)*max(h-2,0)", "int(n+13<=cap)",
            "(n-n//4)*18", "n+3*((n+30)//31)", "min(a//2,b//3,c)",
            "min(abs(a-b),12-abs(a-b))", "int(x*y<0)", "min(x+s,max(x-s,target))",
            "(n-1)//k+1", "min(360,60*((max(t-15,0)+19)//20))",
            "t%60//10")
    n = 0
    for i, ((sig, _), expr) in enumerate(zip(TASKS, refs, strict=True), 1):
        data = sys.modules[__name__]
        ok = verify(i, f"def {sig}: return {expr}", True, data)
        assert ok[0] == "pass", (i, ok)
        assert verify(i, f"def {sig}: return 0", True, data)[0] == "wrong", i
        n += sum(1 for _ in tests(i))
    qs = list(questions())
    assert len(set(qs)) == 12
    print("validated questions", len(qs), "cases", n)


if __name__ == "__main__":
    check()

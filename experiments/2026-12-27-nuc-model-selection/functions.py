"""Frozen Python function tasks, independent reference values and inputs."""
from itertools import product

TASKS = [
    ("tidegap_31(a, b)", "2つの整数 a と b の差の絶対値を返す。"),
    ("pouch9_k7(n)", "Pack n marbles into bags holding at most 9 each. Return the minimum number of bags needed, including zero bags for n=0."),
    ("trimwave_82(x)", "整数 x が -7 未満なら -7、13 より大きければ 13、それ以外は x を返す。"),
    ("ferryflag_74(x)", "Return the integer 1 if x is positive and divisible by 4. Otherwise return the integer 0. Do not return a boolean."),
    ("dials_23(t, d)", "時計の分の表示 t (0〜59) を d 分動かした後の分の表示を0〜59の整数で返す。d は負にもなり、1時間以上動かす場合もある。"),
    ("stairs_6q(n)", "Return the sum of the integers from 1 to n inclusive. For n=0 return 0. Use arithmetic, no loops or sum()."),
    ("jetty_fee_21(n)", "荷物の個数 n は0以上。最初の2個は無料、次の5個は1個11円、8個目以降は1個6円。合計料金を円で返す。"),
    ("trail_overlap_92(a, b, c, d)", "Return the length of the intersection of half-open intervals [a,b) and [c,d). Assume a <= b and c <= d. Touching or disjoint intervals have zero overlap."),
    ("coin10_n4(n)", "0以上の整数 n を最も近い10の倍数に丸めた整数を返す。ちょうど中間なら必ず大きい方にする。"),
    ("next_fri_83(w)", "Monday is 0 and Sunday is 6. Return the number of days from weekday w until the next Friday, strictly after today. On Friday return 7."),
    ("core_mid_15(a, b, c)", "3つの整数を小さい順に並べたとき中央に来る値を返す。同じ値が2つ以上の場合にも対応する。リストやソートは使わない。"),
    ("dawn_rail_29(start, end)", "Given minute numbers in [0,1439], return the elapsed minutes from start to end. If end is earlier, it is on the next day. Equal times mean zero."),
]


def questions():
    for i, (sig, task) in enumerate(TASKS):
        if i % 2 == 0:
            yield (f"Python 3 の関数 {sig} を実装してください。{task}"
                   " 入力と戻り値は整数です。算術演算、比較、論理演算、条件分岐、変数代入、"
                   "min、max、abs、intだけを使えます。解説や使用例を付けず関数を1つだけ書いてください。")
        else:
            yield (f"Write a Python 3 function {sig}. {task} Inputs and output are integers. "
                   "Use only arithmetic, comparisons, boolean logic, conditionals, local assignments, "
                   "min, max, abs and int. Give only the function, without explanation or examples.")


def tests(i):
    if i == 1:
        for a, b in product(range(-9, 10), repeat=2):
            yield (a, b), max(a, b) - min(a, b)
    if i == 2:
        for n in range(201):
            yield (n,), len(range(0, n, 9))
    if i == 3:
        for x in range(-30, 31):
            yield (x,), sorted((-7, x, 13))[1]
    if i == 4:
        for x in range(-44, 45):
            yield (x,), int(x in range(4, 45, 4))
    if i == 5:
        for t, d in product(range(60), (-197,-121,-61,-60,-59,-1,0,1,59,60,61,121,197)):
            yield (t, d), (t+d) % 60
    if i == 6:
        for n in range(201):
            yield (n,), sum(range(n+1))
    if i == 7:
        for n in range(51):
            yield (n,), sum((0 if j <= 2 else 11 if j <= 7 else 6) for j in range(1,n+1))
    if i == 8:
        for a, b, c, d in product(range(-3, 5), repeat=4):
            if a <= b and c <= d:
                yield (a,b,c,d), len(set(range(a,b)) & set(range(c,d)))
    if i == 9:
        for n in range(201):
            yield (n,), min(range(0, 211, 10), key=lambda x: (abs(x-n), -x))
    if i == 10:
        for w in range(7):
            yield (w,), next(k for k in range(1,8) if (k+w) % 7 == 4)
    if i == 11:
        for args in product(range(-6, 7), repeat=3):
            yield args, sorted(args)[1]
    if i == 12:
        for a, b in product((0,1,34,59,60,338,701,720,1024,1399,1438,1439), repeat=2):
            yield (a,b), b-a if b >= a else b+1440-a


if __name__ == "__main__":
    import json
    print(json.dumps(list(questions()), ensure_ascii=False, indent=2))

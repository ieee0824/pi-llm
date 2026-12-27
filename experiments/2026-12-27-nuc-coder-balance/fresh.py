"""Eight previously unused functions, their domains and independent oracles."""
from itertools import product
import functions

TASKS = [
    ("tapshift_572(x, n)", "タップの位置 x を基準に、右に n、次に左に n の3倍だけずらした最終位置を返す。右は正方向、n は0以上。"),
    ("uartmillis_619(n)", "Sending n bytes requires exactly 10 bits per byte at 115200 bits per second. Return the transmission time rounded UP to whole milliseconds. n is nonnegative. Use integer arithmetic."),
    ("ringfill_328(r, w, size)", "リングバッファの次の読み出し位置が r、次の書き込み位置が w である。未読の要素数を返す。位置は0から size-1 までで、末尾の次は0に戻る。r と w が同じなら空。size は2以上。"),
    ("crossspan_914(a, b, c, d)", "Count integers belonging to both closed intervals [a,b] and [c,d]. Assume a <= b and c <= d. Return zero if disjoint."),
    ("medianvalue_364(a, b, c)", "3つの数の中央値を返す。値が重なることもある。並べ替えの関数は使わない。"),
    ("taildigit_816(n)", "Return the second digit from the right of the decimal representation of the magnitude of n. If there is no such digit return 0. n may be negative. Do not convert to a string."),
    ("dropframes_712(n)", "1番から n 番まで連番のフレームを受信した。フレーム番号が5の倍数のものを捨てる。残ったフレーム数を返す。n は0以上。繰り返しは使わない。"),
    ("weekflag_349(day, hour)", "Return integer 1 if a shop is open, otherwise integer 0. It opens Monday to Friday from 9 inclusive to 17 exclusive, and is closed on weekends. Monday is day 0, Sunday is 6. hour ranges from 0 to 23."),
]


def questions():
    for (sig, task), (old_sig, old_task), q in zip(TASKS, functions.TASKS[:8],
                                                   list(functions.questions())[:8], strict=True):
        assert q.count(old_sig) == q.count(old_task) == 1
        yield q.replace(old_sig, sig).replace(old_task, task)


def tests(i):
    if i == 1:
        for x, n in product(range(-20, 21), range(30)):
            yield (x, n), x+n-3*n
    elif i == 2:
        for n in [*range(1601), 4096, 65535, 1_000_000]:
            whole, rest = divmod(n * 10000, 115200)
            yield (n,), whole + int(bool(rest))
    elif i == 3:
        for size in range(2, 22):
            for r, w in product(range(size), repeat=2):
                yield (r, w, size), (w-r if w >= r else size-r+w)
    elif i == 4:
        for a, b, c, d in product(range(-4, 6), repeat=4):
            if a <= b and c <= d:
                yield (a, b, c, d), len(set(range(a, b+1)) & set(range(c, d+1)))
    elif i == 5:
        for row in product(range(-6, 7), repeat=3):
            yield row, sorted(row)[1]
    elif i == 6:
        for n in [*range(-1010, 1011), 777777, -9876543]:
            yield (n,), int(("0"+str(abs(n)))[-2])
    elif i == 7:
        for n in range(601):
            yield (n,), sum(int(j % 5 != 0) for j in range(1, n+1))
    elif i == 8:
        for day, hour in product(range(7), range(24)):
            yield (day, hour), int(day in range(5) and hour in range(9, 17))
    else:
        raise ValueError(i)


def check():
    import fresh
    from check_functions import verify
    expressions = [
        "x-2*n", "(n*10000+115199)//115200", "(w-r)%size",
        "max(0, min(b,d)-max(a,c)+1)", "a+b+c-min(a,b,c)-max(a,b,c)",
        "abs(n)//10%10", "n-n//5", "int(day<5 and 9<=hour<17)",
    ]
    for i, ((sig, _), expr) in enumerate(zip(TASKS, expressions, strict=True), 1):
        assert verify(i, f"def {sig}: return {expr}", True, fresh)[0] == "pass", i
        assert verify(i, f"def {sig}: return 0", True, fresh)[0] == "wrong", i
    return sum(1 for i in range(1, len(TASKS)+1) for _ in tests(i))

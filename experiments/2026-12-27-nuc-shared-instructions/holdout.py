"""Paired Japanese and English function tasks for input-order validation."""
from itertools import product

TASKS = [
    ("hasroom_624(capacity, used, pending)", "容量 capacity のバッファに used バイトが入っている。さらに pending バイトをすべて入れられるなら整数1、入らないなら整数0を返す。0 <= used <= capacity、pending は0以上。"),
    ("ceilbeats_182(ms)", "One timer tick lasts 250 milliseconds. Return the minimum number of whole ticks needed to wait at least ms milliseconds, where ms is nonnegative."),
    ("writecost_148(n, price)", "1件あたり price 円で n 件の書き込みを行う。5件ごとにそのうち1件は無料。請求額を返す。n は0以上、price は正の整数。"),
    ("reachflag_495(x, y, r)", "Starting at (0,0), a robot can move one unit up, down, left or right per step. Return 1 if it can reach (x,y) in at most r steps, 0 otherwise. The budget r is nonnegative."),
    ("audiofloor_382(level)", "信号のレベル level dB を12 dB下げた値を返す。ただし -96 dB より小さくなった場合は -96 を返す。"),
    ("wraptick_156(start, delta)", "A counter ranges from 0 to 99 and wraps in either direction. Return its new value after adding delta to start. delta may be negative and can span many cycles."),
    ("pixoffset_531(x, y, w)", "幅 w ピクセルのRGB画像が行ごとに左から右へ連続して格納されている。1ピクセルは3バイト。左上を(0,0)として、指定された有効な座標(x,y)の先頭バイトのオフセットを返す。"),
    ("thermlimit_815(t)", "Return the fan speed for temperature t in Celsius. The speed is 0 below 40, 50 from 40 up to but not including 70, and 100 at 70 and above."),
]


def tests(i):
    if i == 1:
        for capacity in range(16):
            for used in range(capacity+1):
                for pending in range(20):
                    yield (capacity, used, pending), int(pending <= capacity-used)
    elif i == 2:
        for ms in range(3001):
            yield (ms,), len(range(0, ms, 250))
    elif i == 3:
        for n, price in product(range(101), (1, 2, 7, 11, 149)):
            yield (n, price), sum(price for j in range(1, n+1) if j%5)
    elif i == 4:
        for x, y, r in product(range(-8, 9), range(-8, 9), range(15)):
            yield (x, y, r), int(max(x+y, x-y, y-x, -x-y) <= r)
    elif i == 5:
        for level in range(-144, 25):
            yield (level,), -96 if level < -84 else level-12
    elif i == 6:
        for start, d in product((0, 1, 42, 96, 99), range(-225, 226)):
            n = start + d
            yield (start, d), n - (n//100) * 100
    elif i == 7:
        for w in range(1, 21):
            for x, y in product(range(w), range(10)):
                yield (x, y, w), 3*x + y*(3*w)
    elif i == 8:
        for t in range(-25, 126):
            yield (t,), 50*int(t >= 40) + 50*int(t >= 70)
    else:
        raise ValueError(i)


def check():
    import holdout
    from check_functions import verify
    ref = ["int(used+pending <= capacity)", "(ms+249)//250", "(n-n//5)*price",
           "int(abs(x)+abs(y)<=r)", "max(-96,level-12)", "(start+delta)%100",
           "3*(y*w+x)", "0 if t<40 else (50 if t<70 else 100)"]
    for i, ((sig, _), expr) in enumerate(zip(TASKS, ref, strict=True), 1):
        assert verify(i, f"def {sig}: return {expr}", True, holdout)[0] == "pass"
        assert verify(i, f"def {sig}: return 0", True, holdout)[0] == "wrong"
    return sum(1 for i in range(1, 9) for _ in tests(i))

"""Unseen paired tests for function generation. Odd cases are Japanese."""
from itertools import product
import functions

TASKS = [
    ("blend256_39(a, b, t)", "画素値 a と b を整数の係数 t (0〜256) で直線補間し、小数点以下を切り捨てて返す。t=0で a、t=256で b になる。画素値は0〜255。"),
    ("signedval_86(x)", "Given an unsigned byte x from 0 through 255, return its signed two's complement value in the range -128 through 127. Use arithmetic, no bitwise operations."),
    ("countslot_73(n)", "0から n までの整数のうち3の倍数の個数を返す。0も数に含める。n は0以上。繰り返しは使わない。"),
    ("boundgap_29(lo, hi, x)", "Given lo <= hi, return the distance from x to the closed interval [lo,hi]. For points in the interval the distance is zero."),
    ("sampledelay_43(ms)", "サンプリング周波数は44100Hz。0以上の遅延時間 ms ミリ秒に相当するサンプル数を返す。端数は切り捨てる。"),
    ("heatband_69(c)", "Classify the temperature c in degrees Celsius. Return -1 if c is below 0, 0 for 0 through 39 inclusive and 1 for 40 or higher."),
    ("framepad_47(n)", "長さ n バイトのデータの末尾に何バイト追加すれば全体が16バイトの倍数になるか。0以上の最小の追加バイト数を返す。n は0以上。"),
    ("minsign_26(a, b)", "Return 1 if a and b have strictly opposite signs, and 0 in every other case including zero. Do not return a boolean."),
    ("taxup_72(yen)", "価格 yen 円に消費税8%を上乗せする。税込みの合計金額を1円未満切り捨てで返す。価格は0以上の整数。整数演算だけを使う。"),
    ("boxhit_75(x, y, w, h)", "Return the integer 1 if (x,y) is a valid zero-based pixel coordinate inside an image with width w and height h, else 0. Zero dimensions are allowed. Do not return a boolean."),
    ("volstep_68(v, delta)", "音量 v を delta だけ増減した後の音量を返す。変更後が0未満なら0、100を超えたら100にする。v は0から100まで。"),
    ("scale2x_24(n)", "A device saves samples at 2 bytes each, with an additional 6-byte header for every group of up to 10 samples. Return the total bytes to store n nonnegative samples. An empty stream uses no header or data."),
]


def questions():
    for q, (sig, task), (new_sig, desc) in zip(functions.questions(), functions.TASKS, TASKS, strict=True):
        assert q.count(sig) == q.count(task) == 1
        yield q.replace(sig, new_sig).replace(task, desc)


def tests(i):
    if i == 1:
        for a, b, t in product((0, 1, 23, 254, 255), (0, 2, 124, 255), range(257)):
            yield (a, b, t), a + ((b-a)*t)//256
    elif i == 2:
        for x in range(256):
            yield (x,), int.from_bytes(bytes([x]), "little", signed=True)
    elif i == 3:
        for n in range(501):
            yield (n,), len(range(0, n+1, 3))
    elif i == 4:
        for lo, hi, x in product(range(-4, 6), repeat=3):
            if lo <= hi:
                yield (lo, hi, x), min(abs(t-x) for t in range(lo, hi+1))
    elif i == 5:
        for t in range(2001):
            yield (t,), 44*t + t//10
    elif i == 6:
        for c in range(-90, 121):
            yield (c,), int(c >= 40) - int(c < 0)
    elif i == 7:
        for n in range(321):
            yield (n,), next(p for p in range(16) if (n+p) % 16 == 0)
    elif i == 8:
        for a, b in product(range(-12, 13), repeat=2):
            yield (a, b), int(a*b < 0)
    elif i == 9:
        for n in [*range(1001), 11337, 123456, 9999999]:
            yield (n,), n + n*2//25
    elif i == 10:
        for x, y, w, h in product(range(-2, 9), range(-2, 9), range(8), range(8)):
            yield (x, y, w, h), int(x in range(w) and y in range(h))
    elif i == 11:
        for v, delta in product(range(101), (-155, -100, -31, -1, 0, 1, 14, 99, 200)):
            yield (v, delta), sorted((0, v+delta, 100))[1]
    elif i == 12:
        for n in range(251):
            yield (n,), sum(6+2*min(10, n-j) for j in range(0, n, 10))


def check():
    from check_functions import verify
    import confirmation
    expressions = [
        "(a*(256-t)+b*t)//256", "x if x<128 else x-256", "n//3+1",
        "max(0,lo-x,x-hi)", "ms*44100//1000", "-1 if c<0 else (1 if c>=40 else 0)",
        "(-n)%16", "int((a<0 and b>0) or (b<0 and a>0))", "yen*108//100",
        "int(0<=x<w and 0<=y<h)", "min(100,max(0,v+delta))", "2*n+6*((n+9)//10)"
    ]
    for i, ((sig, _), expr) in enumerate(zip(TASKS, expressions, strict=True), 1):
        assert verify(i, f"def {sig}: return {expr}", True, confirmation)[0] == "pass", i
        assert verify(i, f"def {sig}: return 0", True, confirmation)[0] == "wrong", i

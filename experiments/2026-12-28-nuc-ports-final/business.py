"""Small business functions for a locked matrix comparison, independent of selection."""
from itertools import product
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
WORK = HERE.parents[1] / "build/nuc/ports-final"
sys.path.insert(0, str(HERE.parent / "2026-12-28-nuc-3b-code"))
import coding
from coding import reserve, unseen


INPUTS = HERE / "inputs.json"
TASKS = [
    ("stamp_rewards(held, earned, need)",
     "手持ちのスタンプheld個にearned個を追加し、need個ごとに景品を1個交換できる。交換できる景品の最大個数を整数で返す。heldとearnedは非負整数、needは正の整数。"),
    ("seconds_until_midnight(hour, minute, second)",
     "Return the integer number of seconds from this valid 24-hour time to the next midnight. At 00:00:00 the result is 86400. The three inputs are integers."),
    ("bill_after_coupon(subtotal, coupon, fee)",
     "商品代subtotalからクーポン額couponを引く。商品代の支払いは0円未満にならない。そのあと必ず送料feeを加える。支払総額を整数で返す。入力は非負整数。"),
    ("seat_pairs(rows, seats_per_row)",
     "A theater has a given number of rows, each with seats_per_row seats. Return the maximum integer number of disjoint adjacent pairs in the same row. Both inputs are nonnegative integers."),
    ("rental_days(start, end)",
     "貸出時刻startと返却時刻endは基準時刻からの経過分を表す整数で、0以上でstartはendより小さい。貸出時間は1440分が1日で端数を切り上げる。請求日数を整数で返す。"),
    ("free_megabytes(capacity, used, reserved)",
     "Return the whole megabytes remaining after subtracting both used and reserved from capacity. Return zero when over budget. Inputs are nonnegative integer megabytes."),
    ("meeting_end(hour, minute, duration)",
     "24時間表記の正しい時刻hour時minute分からduration分後の時刻を、その日の午前0時からの分数（0〜1439）で返す。何日後でもよい。入力は非負整数。"),
    ("checked_luggage(total, passengers)",
     "A group of passengers may pool 15 kg of free luggage each. Each kg of their total luggage mass above the group allowance costs 3 credits. The fee is capped at 120 credits for the group. Return the integer fee. total is a nonnegative integer in kg and passengers is a positive integer."),
]


def questions():
    return coding.questions(TASKS)


def tests(i):
    if i == 1:
        for h, e, step in product(range(16), range(21), range(1, 11)):
            yield (h, e, step), len(range(step, h + e + 1, step))
    elif i == 2:
        for h, m, s in product(range(24), (0, 1, 15, 30, 58, 59), range(60)):
            yield (h, m, s), (23 - h) * 3600 + (59 - m) * 60 + 60 - s
    elif i == 3:
        for n, c, f in product(range(21), range(25), (0, 2, 7, 300)):
            yield (n, c, f), n + f - min(n, c)
    elif i == 4:
        for r, s in product(range(14), range(35)):
            yield (r, s), sum(len(range(1, s, 2)) for _ in range(r))
    elif i == 5:
        for start, delta in product((0, 1, 57, 1439, 1440, 5578), range(1, 4401, 7)):
            yield (start, start + delta), len(range(0, delta, 1440))
        for delta in (1439, 1440, 1441, 2880, 2881):
            yield (15, 15 + delta), len(range(0, delta, 1440))
    elif i == 6:
        for c, u, r in product(range(13), range(15), range(9)):
            yield (c, u, r), len(range(u + r, c))
    elif i == 7:
        for h, m, d in product(range(24), range(0, 60, 3), (0, 1, 9, 59, 60, 1440, 1441, 5703)):
            minutes = m + d
            yield (h, m, d), ((h + minutes // 60) % 24) * 60 + minutes % 60
    elif i == 8:
        for mass, p in product(range(210), range(1, 10)):
            yield (mass, p), 3 * len(range(15 * p, min(mass, 15 * p + 40)))
    else:
        raise ValueError(i)


REFERENCES = ("(held+earned)//need", "86400-3600*hour-60*minute-second",
              "max(0,subtotal-coupon)+fee", "rows*(seats_per_row//2)",
              "(end-start+1439)//1440", "max(0,capacity-used-reserved)",
              "(60*hour+minute+duration)%1440", "min(120,3*max(0,total-15*passengers))")


if __name__ == "__main__":
    reserve.samples.validate(sys.modules[__name__], REFERENCES, INPUTS, exclude_first=True,
        other_sets=(reserve.four_tasks, reserve.threshold_tasks, reserve.fresh, reserve, unseen, coding))

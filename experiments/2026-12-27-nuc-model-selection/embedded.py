"""Eight unseen embedded-programming tasks for the confirmation set."""
from itertools import product
import json

import functions

TASKS = [
    ("rgbbyte_17(x, y, width)", "左上を(0,0)とする横幅 width ピクセルの画像を、上から行ごとに左から右へ隙間なく格納する。1ピクセルはRGBの3バイト。座標(x,y)の先頭のバイト位置を0始まりで返す。"),
    ("wordhi_38(word)", "Return the high byte of the unsigned 16-bit integer word as a value from 0 to 255. Use arithmetic only, without bitwise operators."),
    ("samples_91(frames, channels)", "音声データは先頭に44バイトのヘッダがあり、その後に frames 個のフレームがある。各フレームには各チャンネルにつき16ビットのサンプルが1つある。チャンネル数が channels のとき、ヘッダ込みの総バイト数を返す。"),
    ("ringfree_29(size, head, tail)", "A circular buffer of size slots always leaves one slot empty. The next write index is head and the next read index is tail. Both advance modulo size. Equal indices mean empty. Return how many more items can be written before it is full."),
    ("uv_alarm_34(mv, prev)", "電圧 mv が3100未満なら警報を1、3300以上なら0にする。それ以外では前回の警報値 prev (0または1) を維持する。今回の警報値を返す。"),
    ("pwmbyte_26(duty)", "Convert duty, an integer percentage from 0 to 100 inclusive, to a PWM byte. Use a linear scale from 0 to 255 and round down to the next lower integer if needed."),
    ("ledphase_76(ms)", "LEDは時刻0から200ミリ秒ごとに同じ点滅を繰り返す。各周期の最初の70ミリ秒だけ点灯する。時刻 ms (0以上、単位ミリ秒) で点灯中なら1、消灯中なら0を返す。"),
    ("flushspan_48(start, length)", "A write to a 1024-byte buffer starts at offset start and spans length bytes. Return 1 if start and length are nonnegative and the entire write fits, else 0. An empty write at offset 1024 is valid. Return an integer, not a boolean."),
]


def questions():
    # Keep every instruction outside the task text identical to the first set.
    for q, (sig, desc), (new_sig, new_desc) in zip(functions.questions(), functions.TASKS, TASKS):
        assert q.count(sig) == q.count(desc) == 1
        yield q.replace(sig, new_sig).replace(desc, new_desc)


def tests(i):
    if i == 1:
        for w in (1, 2, 3, 7, 32):
            for y in range(5):
                for x in range(w):
                    yield (x, y, w), 3 * (x + w*y)
    elif i == 2:
        for word in range(65536):
            yield (word,), word.to_bytes(2, "big")[0]
    elif i == 3:
        for n, ch in product((0, 1, 2, 21, 273, 48000), (1, 2, 6, 8)):
            yield (n, ch), 44 + n*ch*16//8
    elif i == 4:
        for size in (2, 3, 8, 11, 32):
            for head, tail in product(range(size), repeat=2):
                k = 0
                while (head+k+1) % size != tail:
                    k += 1
                yield (size, head, tail), k
    elif i == 5:
        for mv, prev in product(range(3000, 3401), (0, 1)):
            yield (mv, prev), int(mv < (3300 if prev else 3100))
    elif i == 6:
        for n in range(101):
            yield (n,), divmod(n*255, 100)[0]
    elif i == 7:
        for ms in range(1001):
            yield (ms,), int(any(a <= ms < a+70 for a in range(0, 1001, 200)))
    elif i == 8:
        points = (-1024, -1, 0, 1, 2, 15, 16, 512, 1008, 1022, 1023, 1024, 1025)
        for a, n in product(points, repeat=2):
            yield (a, n), int(a in range(1025) and n in range(1025-a))


if __name__ == "__main__":
    print(json.dumps(list(questions()), ensure_ascii=False, indent=2))

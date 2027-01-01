"""Pin questions by content. The longer cases contain distinct code/data, no padding."""
from functools import cache
from pathlib import Path
import json
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from profile_input import terminal, require, prompts
from board import SUFFIX, digest, points, common, valid_question

# Only these inputs are used to tune the firmware.
DEV = ("deque", "2025B", "dev4k")
# Freshly written tasks, separate data and subjects from development.
HOLDOUT = ("gcd", "tickets", "sensors")


def question(case):
    if case == "deque":
        return ("Write a Python function rolling_max(values, k) returning a list of the "
                "maximum in every consecutive window. Use collections.deque and O(n) time. "
                "Do not modify the input list. Raise ValueError if the window length is "
                "invalid. Include tests for duplicates and negative values. Code only.")
    if case == "gcd":
        return ("二つの正整数の最大公約数を、再帰を使わずに計算するGoの関数を実装して。"
                "標準入力から数を2つ読み、結果だけを表示するmainも含め、コードだけ回答してください。")
    if case == "tickets":
        head = ("Write a Python function that merges tickets with the same key, keeping "
                "the last status and the sum of durations. Preserve the first occurrence "
                "order. Return only the function. Each record is (key, status, duration).\n")
        states = ("open", "queued", "waiting", "closed")
        return head + "\n".join(repr((f"job-{(i*7+3)%13}", states[(i*3)%4], (i*31)%99+1))
                                for i in range(31))
    if case == "sensors":
        head = ("以下のCSVの列は日付、測定地点、最低温度、最高温度です。"
                "各地点について最高気温が30度以上だった日数を数え、日数の降順、同数なら地点の昇順で"
                "返す関数をPythonで書いてください。日付が同じでも地点は異なります。"
                "外部ライブラリ不要。コードだけ返してください。\n")
        rows = ["date,station,low,high"]
        for day in range(1, 29):
            for i in range(8):
                low = 11 + (day*19 + i*13) % 13
                high = low + 6 + (day*7+i*3) % 11
                rows.append(f"2026-07-{day:02d},K{i+1},{low},{high}")
        return head + "\n".join(rows)
    raise ValueError("unknown case")


@cache
def inputs(case, raw=None):
    if case == "2025B":
        d = json.loads((raw / "2025B.json").read_text())["result"]
        values = d["input"]
        require(digest(values) == "2d0231eb48b06a87df57199e82ce4a60adec81598adf4f0ff2b2e42a546d7831",
                "different development input")
        return (values,)
    if case == "dev4k":
        return tuple(prompts("dev4k")[key][0] for key in ("seed", "follow"))
    text = question(case)
    tail = "\n前の仕様に加えて、空入力を検査するテストも付けてください。"
    return tuple(terminal.encode_question(t, 1) for t in (text, text + tail))


def check(raw):
    seen = set()
    for case in DEV + HOLDOUT:
        seq = inputs(case, raw)
        base = seq[0]
        require(len(base) > 56 and points(base, 2)[0] > 16, "two checkpoints required")
        for x in seq:
            valid_question(x, 32)
            require(x[-7:] == SUFFIX and digest(x) not in seen, "duplicate or different template")
            seen.add(digest(x))
            require(common(base, x) >= points(base, 2)[0], "insufficient prefix")
        print(case, [len(x) for x in seq], points(base, 2), digest(base))


if __name__ == "__main__":
    check(Path(sys.argv[1]))

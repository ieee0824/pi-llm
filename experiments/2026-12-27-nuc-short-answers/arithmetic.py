"""Exploratory check of length and response formatting on the same 8 tasks."""
from cases import CASES, ROOT
from score import parse, check_timing
import json
import sys
from pathlib import Path


def report(board_path, math_path):
    short = parse(board_path)
    long = parse(math_path, math_only=True)
    check_timing(math_path, long)
    for key in "ABC":
        exact, equation, lost, prefix, total = [], [], [], 0, 0
        for i in range(13, 21):
            a = short[i, key]
            b = long[i, key]
            assert a.inputs == b.inputs
            assert a.tokens == b.tokens[:len(a.tokens)]
            assert a.stop == "limit" or (a.tokens == b.tokens and b.stop == "eos")
            prefix += len(a.tokens)
            total += len(b.tokens)
            _, expected, prompt = CASES[i - 1]
            formula = prompt.split()[0]
            out = b.text()
            if b.correct(i):
                exact.append(i)
            elif b.stop == "eos" and out.replace(" ", "") == formula + "=" + expected:
                equation.append(i)
            elif b.stop == "limit":
                lost.append(i)
            print(key, i, formula, expected, b.stop, json.dumps(out, ensure_ascii=False))
        print(key, f"exact={exact} equation={equation} limit={lost} matching_short_steps={prefix} total={total}")
    for x, y in ["AB", "BC"]:
        count = sum(long[i, x].ids() == long[i, y].ids() for i in range(13, 21))
        print(x, y, f"same_ids={count}/8")


if __name__ == "__main__":
    if len(sys.argv) == 1:
        report(ROOT / "board.log", ROOT / "math.log")
    elif len(sys.argv) == 3:
        report(Path(sys.argv[1]), Path(sys.argv[2]))
    else:
        raise SystemExit("usage: arithmetic.py [BOARD_LOG MATH_LOG]")

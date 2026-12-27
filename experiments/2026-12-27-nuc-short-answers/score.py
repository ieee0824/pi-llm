"""Score exact integer responses without evaluating any generated code."""
from dataclasses import dataclass
import json
from pathlib import Path
from statistics import median
import sys

from cases import ROOT, CASES, MODES, trials

MODELS = {"QW41": ("309012032", "be34a60c"), "QW4B": ("278139456", "0d780b0f")}


@dataclass
class Answer:
    inputs: tuple
    tokens: list
    stop: str
    first: float
    total: float

    def text(self):
        raw = b"".join(bytes.fromhex(t[-1]) for t in self.tokens if t[-1] != "-")
        return raw.decode("utf-8", errors="replace").strip()

    def correct(self, q):
        return self.stop == "eos" and self.text() == CASES[q - 1][1]

    def ids(self):
        return tuple(t[0] for t in self.tokens)


def parse(path, host=False, math_only=False):
    expected = iter(trials(math_only))
    limit = 32 if math_only else 8
    active = None
    results = {}
    for line in path.read_text().splitlines():
        row = line.split()
        if not row:
            continue
        if host and row[0] == "CASE":
            assert active is None
            fmt, kernel, index = row[1:]
            key = next(k for k in "DEF" if MODES[k] == (fmt, kernel))
            q = int(index)
            continue
        if host and row[0] == "COUNTS":
            assert active is None and row[1:] == ["0", "0"]
            continue
        t = float(row[0])
        fields = row[2:] if row[1] == ">" else row[1:]
        if fields[0] == "MODEL":
            assert not host and active is None
            fmt, size, crc, kernel = fields[1:]
            assert (size, crc) == MODELS[fmt]
        elif fields[0] == "INPUT":
            assert active is None
            if not host:
                q, key, _ = next(expected)
            assert MODES[key] == (fmt, kernel)
            active = q, key
            assert active not in results
            start, inputs, tokens, times = t, tuple(fields[1:]), [], []
        elif fields[0] == "TOKEN":
            assert active and len(fields) == 6
            tokens.append(tuple(fields[1:]))
            times.append(t)
        elif fields[0] == "DONE":
            assert active and 0 < len(times) <= limit
            assert start < times[0] <= times[-1] <= t
            stop = fields[1]
            assert stop == "eos" or (stop == "limit" and len(tokens) == limit)
            for i, tok in enumerate(tokens):
                assert (tok[0] in ("151643", "151645")) == (tok[-1] == "-") == (stop == "eos" and i == len(tokens) - 1)
            results[active] = Answer(inputs, tokens, stop, times[0] - start, times[-1] - start)
            active = None
        elif fields[0] == "ERROR":
            raise ValueError(line)
    assert active is None
    if not host:
        assert next(expected, None) is None and fields == ["DETACHED"]
        assert (fmt, kernel) == ("QW41", "tile")
    questions = range(13, 21) if math_only else range(1, 25)
    assert set(results) == {(i, k) for i in questions for k in ("DEF" if host else "ABC")}
    return results


def report(results):
    keys = "ABCDEF" if (1, "D") in results else "ABC"
    nums = range(1, 25)
    print("q kind expected [condition: result, stop, text]")
    for i, (kind, goal, _) in enumerate(CASES, 1):
        out = {}
        for key in keys:
            r = results[i, key]
            assert r.inputs == results[i, "A"].inputs
            out[key] = [int(r.correct(i)), r.stop, r.text()]
        print(i, kind, goal, json.dumps(out, ensure_ascii=True))
    for key in keys:
        rows = [results[i, key] for i in nums]
        correct = [r.correct(i) for i, r in enumerate(rows, 1)]
        limited = sum(r.stop == "limit" for r in rows)
        print(key, *MODES[key], f"correct={sum(correct)}/24 limit={limited}",
              f"python={sum(correct[:12])}/12 math={sum(correct[12:20])}/8 copy={sum(correct[20:])}/4")
        if key in "ABC":
            latency = [r.first for r in rows]
            rate = sum(len(r.tokens) for r in rows) / sum(r.total for r in rows)
            print(key, f"first_s={median(latency):.5f} range={min(latency):.5f}..{max(latency):.5f} incl_input={rate:.4f}")
    for left, right in ("AB", "BC", "DE", "EF", "BD"):
        if right not in keys:
            continue
        lost, gained, changed = [], [], []
        bits = steps = 0
        for i in nums:
            a, b = results[i, left], results[i, right]
            if a.correct(i) and not b.correct(i):
                lost.append(i)
            if not a.correct(i) and b.correct(i):
                gained.append(i)
            if a.ids() != b.ids():
                changed.append(i)
            steps += max(len(a.tokens), len(b.tokens))
            bits += sum(x[:4] == y[:4] for x, y in zip(a.tokens, b.tokens))
        print(left + "->" + right, f"lost={lost} gained={gained} changed={changed} same_ids={24-len(changed)}/24 bits={bits}/{steps}")


def check_timing(path, results):
    """Compare CLI measurements to the independently timestamped trace."""
    records = [dict(field.split("=") for field in line.split()[3:])
               for line in path.read_text().splitlines() if " NUC timing " in line]
    assert len(records) == len(results)
    first_errors, span_errors = [], []
    for result, fields in zip(results.values(), records):
        assert len(result.tokens) == int(fields["predictions"])
        assert len(result.inputs) == int(fields["inputs"]) and int(fields["reused"]) == 0
        first_errors.append(abs(result.first - float(fields["first_s"])))
        span_errors.append(abs(result.total - result.first - float(fields["decode_s"])))
    print(f"timings={len(records)} max_first_delta_s={max(first_errors):.6f} max_decode_delta_s={max(span_errors):.6f}")


if __name__ == "__main__":
    if len(sys.argv) > 3:
        raise SystemExit("usage: score.py [BOARD_LOG [HOST_LOG]]")
    path = Path(sys.argv[1]) if len(sys.argv) >= 2 else ROOT / "board.log"
    board = parse(path)
    check_timing(path, board)
    if len(sys.argv) != 2:
        board.update(parse(Path(sys.argv[2]) if len(sys.argv) == 3 else ROOT / "host.log", host=True))
    report(board)

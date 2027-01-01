"""Local special judges for the ICPC Japan domestic rounds, 2022–2026.

The construction checks follow the validators in the official judgedata.zip
files. The numeric tolerances come from each problem's Output section.
"""

import re
from decimal import Decimal, DecimalException, localcontext


_TOLERANCE = {"2022G": "1e-8", "2024I": "1e-9", "2026I": "1e-4", "2026J": "1e-4"}
_REAL = re.compile(rb"[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?")


def _numeric(expected, actual, tolerance):
    answers, values = expected.split(), actual.split()
    if not answers or len(answers) != len(values):
        return False
    with localcontext() as ctx:
        ctx.prec = 300
        eps = Decimal(tolerance)
        for answer, value in zip(answers, values):
            if len(value) > 256 or not _REAL.fullmatch(value):
                return False
            ref = Decimal(answer.decode("ascii"))
            got = Decimal(value.decode("ascii"))
            if abs(got - ref) > eps * max(1, abs(ref)):
                return False
    return True


def _integer(word):
    # All construction outputs fit into signed 32 bits. Reject Python-only
    # spellings such as 1_000 and noncanonical integer tokens like 01.
    if len(word) > 11:
        raise ValueError
    value = int(word)
    if str(value).encode() != word:
        raise ValueError
    return value


def _possible(ref, out, size, *, lower=False):
    """Compare feasibility, then skip the example witness in the answer file."""
    yes, no = (b"yes", b"no") if lower else (b"Yes", b"No")
    decision = next(ref)
    if decision not in (yes, no) or next(out) != decision:
        raise ValueError
    if decision == no:
        return False
    for _ in range(size):
        next(ref)
    return True


def _returned(line):
    balance = 0
    for statue in line:
        balance += 1 if statue == ord("+") else -1
        if balance < 0:
            return False
    return balance == 0


def _village(n, inp, ref, out):
    m, rows, cols = int(next(inp)), next(inp), next(inp)
    if not _possible(ref, out, n):
        return True
    grid = [next(out) for _ in range(n)]
    if any(len(row) != m or row.strip(b"+-") for row in grid):
        return False
    return ([_returned(row) for row in grid] == [c == ord("1") for c in rows]
            and [_returned(col) for col in zip(*grid)] == [c == ord("1") for c in cols])


def _seats(n, inp, ref, out):
    # The official 2023 C checker also requires a line break after each row.
    positions = {}
    for i in range(n):
        row = next(out).split()
        if len(row) != n:
            return False
        for j, word in enumerate(row):
            next(ref)
            student = _integer(word)
            if not 1 <= student <= n * n or student in positions:
                return False
            positions[student] = (i, j)
    original = [int(next(inp)) for _ in range(n * n)]
    for index, student in enumerate(original):
        y, x = positions[student]
        for step in (1, n):
            if index < step or (step == 1 and index % n == 0):
                continue
            yy, xx = positions[original[index - step]]
            if abs(y - yy) + abs(x - xx) < n // 2:
                return False
    return True


def _houses(n, inp, ref, out):
    colors = [int(next(inp)) for _ in range(n)]
    if not _possible(ref, out, n * n):
        return True
    grid = [[_integer(next(out)) for _ in range(n)] for _ in range(n)]
    if any(not 0 <= x <= n for row in grid for x in row):
        return False
    for _ in range(4):
        if [next(filter(None, row), 0) for row in grid] != colors:
            return False
        grid = list(zip(*reversed(grid)))
    return True


def _cards(n, inp, ref, out):
    sums = [int(next(inp)) for _ in range(n)]
    if not _possible(ref, out, 2 * n):
        return True
    red = [_integer(next(out)) for _ in range(n)]
    blue = [_integer(next(out)) for _ in range(n)]
    return (sorted(red) == sorted(blue)
            and all(abs(x) <= 10**9 for x in red)
            and [x + y for x, y in zip(red, blue)] == sums)


def _flights(n, inp, ref, out):
    routes = {v: (int(next(inp)), int(next(inp))) for v in range(2, n + 1)}
    if not _possible(ref, out, n - 1, lower=True):
        return True
    visited = {1}
    for time in range(n - 1):
        v = _integer(next(out))
        if v not in routes or v in visited:
            return False
        parent, deadline = routes[v]
        if parent not in visited or time > deadline:
            return False
        visited.add(v)
    return True


def _dogs(n, inp, ref, out):
    state, target = bytearray(next(inp)), next(inp)
    if not _possible(ref, out, 1, lower=True):
        return True
    moves = next(out)
    if len(moves) > 10_000 or moves.strip(b"AB"):
        return False
    for move in moves:
        first, second = b"ab" if move == ord("A") else b"ba"
        i = state.index(first)
        j = state.index(second, i + 1)
        state[i], state[j] = second, first
    return state == target


_CONSTRUCTION = {
    "2022E": _village, "2023C": _seats, "2024E": _houses,
    "2024G": _cards, "2025E": _flights, "2025F": _dogs,
}
SPECIAL = set(_CONSTRUCTION) | set(_TOLERANCE)


def check(problem: str, data: bytes, expected: bytes, actual: bytes) -> bool:
    """Judge one complete input file, including all its test cases."""
    if problem not in SPECIAL:
        raise ValueError(f"no special judge for {problem}")
    try:
        if problem in _TOLERANCE:
            return _numeric(expected, actual, _TOLERANCE[problem])
        inp, ref = iter(data.split()), iter(expected.split())
        if problem == "2023C":
            out = (row for row in actual.split(b"\n") if row.strip())
        else:
            out = iter(actual.split())
        while (n := int(next(inp))) != 0:
            if not _CONSTRUCTION[problem](n, inp, ref, out):
                return False
        if problem == "2022E" and next(inp) != b"0":
            return False
        return all(next(it, None) is None for it in (inp, ref, out))
    except (StopIteration, ValueError, DecimalException):
        return False

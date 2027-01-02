"""Offline protocol, checks and metrics for one measured Q8 projection series."""
from statistics import median
import re

DEV = "merge"
FRESH = ("go", "rust", "routes")
INPUTS = {
    DEV: (59, 64, "9f40cde6a708a4448eafded103996c2bfe14da315a2db74ab3e9a3614e62153f"),
    "go": (76, 96, "1b9174d3498b0560df964cfcf683303ad2033622e98a4892ea71310c24a5232f"),
    "rust": (88, 96, "9375e443e0e32f34cea7c39fe239b46de2de0ecd53c9dabeafca00431c427a78"),
    "routes": (4096, 96, "665dc2d7490f6578b8c717549be93569a1fe611e10f74271a2b3fbd25321e212"),
}
MICRO_ROWS = (8192, 2048, 32768, 2048, 256)
ROWS = 248320 + 30 * 12288
BLOCKS = ROWS * 64
MODES = range(5)


def require(condition, message):
    if not condition:
        raise ValueError(message)


def order():
    for trial in MODES:
        for step in MODES:
            yield trial, (trial + step) % 5


def schedule(name, winner=None):
    if name == DEV:
        for mode in MODES:
            yield 0, mode
        for trial, mode in order():
            yield trial + 1, mode
    else:
        require(name in FRESH and winner in range(1, 5), "unselected case")
        yield 0, 0
        yield 0, winner
        for i, m in enumerate("ABBA" if name == "routes" else "ABBABAAB"):
            yield i//2 + 1, 0 if m == "A" else winner


def expected(mode, n):
    if mode == 0:
        return [0] * 3
    return [n*32, n*16, n*16] if mode == 1 else [0, 0, n*64]


def verify_cpus(s):
    require(s["ids"] == [0, 2, 3, 1] and s["entered"] == s["restored"]
            and all(len(s[k]) == 4 and min(s[k]) > 0 for k in ("entered", "work")),
            "missing work or CPU guard")


def validate_micro(row):
    s = row["stats"]
    verify_cpus(s)
    require(row["mode"] in MODES and row["trial"] in MODES and row["hz"] > 0
            and len(row["shape"]) == len(MICRO_ROWS) and min(row["shape"]) > 0
            and sum(row["shape"]) == s["ticks"][1] > row["prep"] > 0,
            "bad Q8 timings")
    require(s["work"] == [sum(MICRO_ROWS)//8] * 4
            and row["dot"] == expected(row["mode"], MICRO_ROWS[2]*4),
            "CPU or packed block accounting")


def validate(row):
    n = row["predictions"] - 1
    mode = row["variant"]
    require(mode in MODES and row["audit"] == (row["round"] == 0), "bad mode")
    require((row["inputs"], row["limit"], row["input_hash"]) == INPUTS[row["case"]], "wrong input")
    require(n > 0 and n < row["limit"] and (n + 1 == row["limit"] or row["eog"]),
            "wrong token count")
    dot = row["dot"]
    require(len(dot) == 3 and min(dot) >= 0 and sum(dot) == (n*BLOCKS if mode else 0),
            "unexpected projection count")
    if mode != 1:
        require(dot[0] == dot[1] == 0, "unexpected digit packing")
    stats = row["stats"]
    verify_cpus(stats)
    require(all((k in stats) == row["audit"] for k in ("routes", "logits")), "audit state")
    for key in [row["first"], row["top2"]] + ([stats["routes"], stats["logits"]] if row["audit"] else []):
        require(re.fullmatch("[0-9a-f]{64}", key), "missing score digest")
    t0, q0, p0, t1, q1, p1 = row["phase"]
    d = row["decode"]
    opt = row["opt"]
    require(len(d) == 13 and len(opt) == 8 and min(opt[:6]) > 0 and min(d) >= 0
            and sum(opt[:6]) == d[1] == q1 - q0 and sum(d[:7]) <= t1-t0
            and t1 == stats["total"] and q1 == stats["ticks"][1]
            and sum(stats["ticks"]) - sum(d[:7]) <= t0
            and all(a >= b for a,b in zip(stats["ticks"], d[:7], strict=True))
            and 0 <= p1-p0 <= d[1] and 0 <= p0 <= q0 <= t0 and opt[6] >= opt[7],
            "timing partition")
    require(row["hz"] > 0 and 0 < row["first_s"] < row["total_s"]
            and 0 < row["decode_s"] <= row["total_s"] - row["first_s"]
            and row["visible"] == n + 1 - int(row["eog"])
            and row["tps"] == (row["visible"] - 1) / row["decode_s"], "Mac timing")
    require(row["emit"][0] == row["predictions"] and row["emit"][1] == row["emit"][3] == 0
            and row["emit"][2] > 0, "overlap or missing output")
    require(row["skipped"] == 0 and row["mode"] == "16-127", "cache or input configuration")


def compare_identity(ref, row):
    require(all(ref[k] == row[k] for k in ("first", "top2", "eog", "predictions", "input_hash")),
            "answer changed")
    if row["audit"]:
        require(ref["audit"] and all(ref["stats"][k] == row["stats"][k] for k in ("routes", "logits")),
                "logit or expert mismatch")


def check_series(rows, name, winner=None):
    require([(r["round"], r["variant"]) for r in rows] == list(schedule(name, winner)),
            "missing or reordered trial")
    digits = None
    for r in rows:
        validate(r)
        require(r["case"] == name, "mixed cases")
        compare_identity(rows[0], r)
        if r["variant"] == 1:
            require(digits is None or r["dot"] == digits, "unstable eligibility")
            digits = r["dot"]


def metrics(row):
    n = row["predictions"] - 1
    factor = 1e3 / (n * row["hz"])
    vocab, qkv = row["opt"][:2]
    return {"target_ms": (vocab + qkv) * factor, "vocab_ms": vocab * factor,
            "qkv_ms": qkv * factor, "q8_ms": row["decode"][1] * factor,
            "model_ms": (row["phase"][3]-row["phase"][0]) * factor,
            "tps": row["tps"], "first_s": row["first_s"]}


def choose(rows):
    check_series(rows, DEV)
    timings = {m: [metrics(r)["target_ms"] for r in rows
                   if r["variant"] == m and not r["audit"]] for m in MODES}
    best = min(range(1, 5), key=lambda m: median(timings[m]))
    wins = sum(b < a for b, a in zip(timings[best], timings[0], strict=True))
    return best, wins, wins >= 3 and median(timings[best]) < median(timings[0])

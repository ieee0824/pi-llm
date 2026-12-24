"""Offline greedy decoding replay. Proposers only see committed input and output IDs."""
from collections import Counter
from dataclasses import dataclass
from hashlib import sha256
from itertools import product
from pathlib import Path
from random import Random
import re

EXP = Path(__file__).resolve().parents[1]
CAP = 8
EMPTY = (0, None, ())


def z_values(v):
    z = [len(v)] + [0] * (len(v) - 1)
    left = right = 0
    for i in range(1, len(v)):
        if i < right:
            z[i] = min(right - i, z[i - left])
        while i + z[i] < len(v) and v[z[i]] == v[i + z[i]]:
            z[i] += 1
        if right < i + z[i]:
            left, right = i, i + z[i]
    return z


def reverse_z(h, d):
    z = z_values(h[::-1])
    best = EMPTY
    for shift in range(d, len(h)):
        match = min(CAP, z[shift])
        if match > best[0]:
            start = len(h) - shift
            best = (match, start, tuple(h[start:start + d]))
    return best


def naive(h, d):
    for k in range(min(CAP, len(h) - d), 0, -1):
        for end in range(len(h) - d, k - 1, -1):
            if h[end - k:end] == h[-k:]:
                return k, end, tuple(h[end:end + d])
    return EMPTY


class Links:
    """Sparse representation of head[4096] and prev[2048], zero is the null link."""
    def __init__(self, tokens):
        self.ids = []
        self.head = {}
        self.prev = []
        self.extend(tokens)

    def extend(self, tokens):
        for v in tokens:
            bucket = v & 4095
            self.prev.append(self.head.get(bucket, 0))
            self.ids.append(v)
            self.head[bucket] = len(self.ids)
        assert len(self.ids) <= 2048

    def suggest(self, d):
        h = self.ids
        best = EMPTY
        end = self.prev[-1]
        while end:
            if end + d <= len(h):
                k = 0
                while k < min(CAP, end) and h[end - 1 - k] == h[-1 - k]:
                    k += 1
                if k > best[0]:
                    best = (k, end, tuple(h[end:end + d]))
                    if k == CAP:
                        break
            end = self.prev[end - 1]
        return best


def confirm():
    def check(h):
        links = Links(h)
        for d in (1, 3):
            gold = naive(h, d)
            assert reverse_z(h, d) == links.suggest(d) == gold

    short = 0
    for length in range(1, 10):
        for h in product((17, 4113, 18), repeat=length):
            check(h)
            short += 1
    check([17] * 2048)
    check(([17, 18, 19] * 683)[:2048])
    check([17 + 4096 * (i % 24) for i in range(2048)])
    rng = Random(2026122405)
    for _ in range(32):
        check([rng.randrange(102400) for _ in range(2048)])
    print(f"matching short={short} long=35 lengths=2 comparisons={(short+35)*2} differences=0")


@dataclass(frozen=True)
class Request:
    path: str
    line: int
    x: tuple
    y: tuple

    @property
    def day(self):
        return self.path[8:10]


def requests():
    files = sorted((EXP.glob("2026-12-23-sarashina-*/*.log")))
    files += [EXP / f"2026-12-24-sarashina-{s}" for s in (
        "kv2048-ram/pi.log", "k8v7-fast/board-pair.log", "k8v7-fast/board-pair-smoke.log")]
    data = []
    counts = Counter()
    for path in sorted(files):
        buf = path.read_bytes()
        if b"PROFILE Y 1 " not in buf:
            continue
        name = str(path.relative_to(EXP))
        print("source", sha256(buf).hexdigest(), name)
        counts["files"] += 1
        current = None
        for line, row in enumerate(buf.decode("utf8", errors="replace").splitlines(), 1):
            if row.startswith("INPUT "):
                if current and profile_y:
                    counts["unfinished"] += 1
                current = (line, tuple(map(int, row.split()[1:])))
                y = []
                profile_y = False
            elif current and row.startswith("PROFILE Y 1 "):
                profile_y = True
            elif current and row.startswith("TOKEN ") and profile_y:
                _, num, best, *_ = row.split()
                assert int(num) == len(y) + 1, (path, line)
                y.append(int(best))
            elif current and row.startswith("STATS "):
                if profile_y:
                    stats = re.search(r"tokens=(\d+) eos=(\d+)", row)
                    assert stats and int(stats[1]) == len(y)
                    assert bool(int(stats[2])) == (y[-1] == 2)
                    assert 2 not in y[:-1]
                    counts["complete"] += 1
                    if len(y) < 2:
                        counts["short"] += 1
                    else:
                        data.append(Request(name, current[0], current[1], tuple(y)))
                current = None
        if current and profile_y:
            counts["unfinished"] += 1
    unique = {}
    for r in sorted(data, key=lambda s: (-len(s.y), s.path, s.line)):
        if r.x in unique:
            counts["dupe"] += 1
            if unique[r.x].y[:len(r.y)] != r.y:
                counts["conflicting_dupe"] += 1
        else:
            unique[r.x] = r
    counts["unique"] = len(unique)
    assert counts["complete"] == counts["unique"] + counts["dupe"] + counts["short"]
    print("data", " ".join(f"{k}={counts[k]}" for k in
          ("files", "complete", "unfinished", "short", "dupe", "conflicting_dupe", "unique")))
    return sorted(unique.values(), key=lambda s: (s.path, s.line))

def replay(r, m, d):
    # First prediction is from prefill and is always known at the first lookup.
    index = Links(r.x + r.y[:1])
    now = 1
    counts = Counter(positions=len(r.y) - 1)
    while now < len(r.y):
        counts["calls"] += 1
        proposal = ()
        if now + d + 1 <= len(r.y):
            match = index.suggest(d)
            assert match == reverse_z(index.ids, d) == naive(index.ids, d)
            if match[0] >= m:
                counts["tries"] += 1
                proposal = match[2]
        # No true continuation is accessed above this point in the iteration.
        accepted = 0
        for v in proposal:
            if v != r.y[now + accepted]:
                break
            accepted += 1
        if proposal:
            counts[f"a{accepted}"] += 1
        counts["saved"] += accepted
        counts["extra"] += len(proposal) - accepted
        index.extend(proposal[:accepted] + (r.y[now + accepted],))
        now += accepted + 1
    assert index.ids == list(r.x + r.y)
    assert counts["calls"] + counts["saved"] == counts["positions"]
    assert counts["saved"] + counts["extra"] == counts["tries"] * d
    return counts


def report(name, data, m, d):
    rows = [replay(r, m, d) for r in data]
    total = sum(rows, Counter())
    saved, tries, n = total["saved"], total["tries"], total["positions"]
    hist = "/".join(str(total[f"a{i}"]) for i in range(d + 1))
    rates = [100 * c["saved"] / c["positions"] for c in rows]
    breakeven = f"{1 + saved/tries:.4f}" if tries else "-"
    print(f"{name} m={m} d={d} n={n} calls={total['calls']} tries={tries} accepted_hist={hist}"
          f" saved={saved} pct={100*saved/n:.3f} extra={total['extra']} breakeven={breakeven}"
          f" helped={sum(x>0 for x in rates)}/{len(data)} range_pct={min(rates):.2f}..{max(rates):.2f}")
    if name == "all" and m == 2 and d == 1:
        for r, c in zip(data, rows):
            print(f" row {r.path}#{r.line} in={len(r.x)} out={len(r.y)}"
                  f" tries={c['tries']} saved={c['saved']} extra={c['extra']}")


if __name__ == "__main__":
    print("script", sha256(Path(__file__).read_bytes()).hexdigest())
    confirm()
    records = requests()
    for name, group in [("all", records)] + [(day, [r for r in records if r.day == day]) for day in ("23", "24")]:
        if not group:
            continue
        for m in (1, 2, 4):
            for d in (1, 3):
                report(name, group, m, d)
    print("PASS matching and replay")

"""Exploratory cost scenarios. The optimum uses future answers and is not a policy."""
from collections import Counter
from contextlib import redirect_stdout
from io import StringIO
from pathlib import Path
from hashlib import sha256
import replay


def choices(r):
    steps = [{} for _ in r.y]
    h = replay.Links(r.x + r.y[:1])
    for t in range(1, len(r.y)):
        for d in (1, 3):
            if t+d+1 > len(r.y):
                continue
            k, origin, draft = h.suggest(d)
            if not k:
                continue
            good = 0
            for v in draft:
                if v != r.y[t+good]:
                    break
                good += 1
            steps[t][d] = k, origin, good
        h.extend((r.y[t],))
    return steps


def hindsight(steps, cost):
    n = len(steps)
    dp = [0.0] * (n+1)
    for t in range(n-1, 0, -1):
        dp[t] = 1 + dp[t+1]
        for d, (_, _, a) in steps[t].items():
            dp[t] = min(dp[t], cost[d] + dp[t+1+a])
    return dp[1]


def fixed(r, steps, m, d):
    stats = Counter()
    sources = Counter()
    t = 1
    while t < len(steps):
        k, origin, a = steps[t].get(d, (0, None, 0))
        if k < m:
            t += 1
            stats[0] += 1
            continue
        if origin + d <= len(r.x):
            source = "input"
        elif origin >= len(r.x):
            source = "generated"
        else:
            source = "mixed"
        sources[source, "attempt"] += 1
        sources[source, "saved"] += a
        stats[d] += 1
        t += a + 1
    original = replay.replay(r, m, d)
    assert stats[0] + stats[d] == original["calls"] and stats[d] == original["tries"]
    return stats, sources


def main():
    print("script", sha256(Path(__file__).read_bytes()).hexdigest())
    with redirect_stdout(StringIO()):
        records = replay.requests()
    seq = [choices(r) for r in records]
    n = sum(len(s)-1 for s in seq)
    print(f"data requests={len(records)} positions={n}")
    stats = {}
    for m in (1, 2, 4):
        for d in (1, 3):
            s, c = zip(*(fixed(r, steps, m, d) for r, steps in zip(records, seq)))
            stats[m,d] = sum(s, Counter())
            split = sum(c, Counter())
            print(f"m={m} d={d} attempts/saved", *(f"{name}={split[name,'attempt']}/{split[name,'saved']}"
                  for name in ("input", "mixed", "generated")))
    print("assumed c2 c4 | sequential | fixed costs for (m,d) 11 13 21 23 41 43 | hindsight | best_possible_saving_pct")
    for c2, c4 in ((1,1),(1.25,2),(1.5,2.5),(1.75,3),(2,4)):
        cost = {0:1, 1:c2, 3:c4}
        fixed_cost = [s[0] + s[d]*cost[d] for (m,d), s in stats.items()]
        lower = sum(hindsight(steps, cost) for steps in seq)
        assert lower <= min(n, *fixed_cost)
        if c2 == 2:
            assert lower == n
        print(f"{c2:.2f} {c4:.2f} | {n} |", " ".join(f"{a:.2f}" for a in fixed_cost),
              f"| {lower:.2f} | {(1-lower/n)*100:.3f}")


if __name__ == "__main__":
    main()

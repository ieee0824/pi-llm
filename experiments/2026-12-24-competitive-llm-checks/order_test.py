"""Check the simple sort against two independent subset-DP objectives."""
from hashlib import sha256
from pathlib import Path
import random
import order


def optimum(requests, previous):
    # Use a direct loop with the cap built in, independent of the sort code.
    def cost(a, b):
        hits = 0
        for j in range(min(len(a), len(b) - 1)):
            if a[j] != b[j]:
                break
            hits += 1
        if hits == 1:
            hits = 0
        return len(b) - hits, sum(range(hits+1, len(b)+1))

    n = len(requests)
    edges = [[cost(a,b) for b in requests] for a in requests + [previous]]
    dp = [dict() for _ in range(1 << n)]
    dp[0][n] = (0,0)
    inf = (1 << 60, 1 << 60)
    for mask, ends in enumerate(dp[:-1]):
        for last, (p, q) in ends.items():
            todo = ((1 << n)-1)^mask
            while todo:
                bit = todo & -todo
                todo -= bit
                j = bit.bit_length()-1
                a, b = edges[last][j]
                nxt = dp[mask | bit]
                u, v = nxt.get(j, inf)
                nxt[j] = min(u, p+a), min(v, q+b)
    return tuple(map(min, zip(*dp[-1].values())))


def test():
    for file in (__file__, order.__file__):
        print(sha256(Path(file).read_bytes()).hexdigest(), Path(file).name)
    rng = random.Random(2026122407)
    for n in range(1, 11):
        gaps = [[], []]
        for _ in range(32):
            words = []
            for _ in range(n+1):
                mode = rng.randrange(5)
                if words and mode < 2:
                    x = rng.choice(words)
                    words.append(x[:] if mode == 0 else x[:rng.randint(1, len(x))])
                else:
                    words.append([9] + [rng.randrange(3) for _ in range(rng.randrange(1,18))])
            previous = words.pop(rng.randrange(n+1))
            for old in ([], previous):
                gold = optimum(words, old)
                plan = order.plan(words, old)["planned"]
                assert sorted(plan["order"]) == list(range(n))
                for j, metric in enumerate(("fresh","query_key_pairs")):
                    gaps[j].append(plan[metric] - gold[j])
        print(f"n={n} cases={len(gaps[0])} gaps={[(min(g),max(g)) for g in gaps]}")
        assert not any(gaps[0]) and not any(gaps[1])
    print("PASS 640 cases, both objectives")
    requests = [[9,11,111,2,8], [9,12,121,2,8], [9,13,131,2,8],
                [9,11,112,2,8], [9,12,122,2,8], [9,13,132,2,8]]
    before = [9,13,130,2,8]
    print("example", order.plan(requests,before))


if __name__ == "__main__":
    test()

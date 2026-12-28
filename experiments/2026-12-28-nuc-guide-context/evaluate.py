"""Score causal one-proposal strategies, retaining every trial and expense."""
from pathlib import Path
import sys

from build import HERE
sys.path.insert(0, str(HERE.parent/"2026-12-28-nuc-3b-multistep"))
import project as p

CONFIGS = [(seed, lag) for seed in (42, 43) for lag in range(3)]
COSTS = p.costs_from(p.HERE/"widths/fits.csv")[:2]


def read(seqs, log):
    old = p.read_heads(seqs)
    rows = iter(log.read_text().splitlines())
    assert next(rows) == "HISTORY BEGIN"
    heads = {}
    for q, seq in seqs.items():
        for i, step in enumerate(seq):
            line = next(rows)
            if step.token >= 151643:
                assert line == f"STOP {q} {i}" and i == len(seq)-1
                continue
            tag, a, b, *values = line.split()
            assert tag == "ROW" and (int(a), int(b)) == (q, i)
            assert len(values) == (2 if i < 2 else 14)
            assert p.result(values) == old[q, i][0]
            heads[q, i] = {None: p.result(values)}
            if i >= 2:
                for n, cfg in enumerate(CONFIGS, start=1):
                    heads[q, i][cfg] = p.result(values[2*n:2*n+2])
    assert next(rows) == "HISTORY END 717" and not list(rows)
    return heads


def choose(rule, cut, old, new, fallback):
    if rule == "replace":
        best = new
    else:
        assert rule in ("higher", "agree")
        best = max((old, new), key=lambda r: r[1])
        if rule == "agree":
            cut = 30 if old[0] == new[0] else 70
    return best[0] if best[1] >= p.f32(cut/100) else fallback


def walk(q, seq, heads, cfg, rule, cut, limit=128):
    i = singles = pairs = hits = calls = 0
    while i < len(seq)-1:
        proposal_id = p.SKIP
        if i+2 < limit:
            options = heads[q, i]
            if i < 2 or cfg is None:
                proposal_id = seq[i].choose("prefer", 50)
            else:
                calls += 1  # paid for abstentions too
                proposal_id = choose(rule, cut, options[None], options[cfg], seq[i].copy)
        i += 1
        if proposal_id == p.SKIP:
            singles += 1
        else:
            assert 0 <= proposal_id < 151643
            pairs += 1
            if proposal_id == seq[i].token:
                hits += 1
                i += 1
    assert i == len(seq)-1 == singles+pairs+hits
    return singles, pairs, hits, calls


def cost(row, fee):
    one, two, _, calls = row
    return one*COSTS[0] + two*COSTS[1] + calls*fee


def run(seqs, heads):
    base = {q: walk(q, seq, heads, None, "baseline", 50) for q, seq in seqs.items()}
    for q in base:
        assert base[q][:3] == p.simulate(seqs[q], "prefer", 50)
    ref = p.combine(base.values())
    assert ref == (149, 323, 235, 0)
    all_rows, questions = [], []

    def add(cfg, rule, cut):
        raw = {q: walk(q, seq, heads, cfg, rule, cut) for q, seq in seqs.items()}
        one, two, hits, calls = total = p.combine(raw.values())
        seed, lag = cfg or (0, 0)
        fee = lag * .2 + .5 * (rule in ("higher", "agree"))
        key = dict(rule=rule, cut=cut, seed=seed, lag=lag)
        ms = cost(total, fee)
        ref_ms = cost(ref, 0)
        omit = []
        for q, row in raw.items():
            a, b, h, c = row
            leave = (ref_ms-cost(base[q], 0))/(ms-cost(row, fee))
            omit.append(leave)
            questions.append(dict(key, q=q, w1=a, w2=b, hits=h, calls=c,
                                  estimated_ms=round(cost(row, fee), 6), omit_ratio=round(leave, 8)))
        def pps(factor):
            return round(707000/cost(total, factor*fee), 6)
        all_rows.append(dict(key, w1=one, w2=two, hits=hits, passes=one+two, calls=calls,
                             surcharge_ms=round(calls*fee, 4), estimated_s=round(ms/1000, 6),
                             pps=pps(1), output_ps=round(700000/ms, 6), free_pps=pps(0),
                             double_pps=pps(2), ratio=round(ref_ms/ms, 8),
                             omit_min=round(min(omit), 8), omit_max=round(max(omit), 8)))

    assert sum(step.token < 151643 for seq in seqs.values() for step in seq[1:]) == 700
    add(None, "baseline", 50)
    for cfg in CONFIGS:
        for rule in ("replace", "higher", "agree"):
            for threshold in ((0,) if rule == "agree" else p.CUTOFFS):
                add(cfg, rule, threshold)
    return all_rows, questions


def report(rows):
    primary = {(r["rule"],r["lag"],r["seed"]): r for r in rows if r["cut"] in (50,0)}
    baseline = primary["baseline",0,0]
    assert baseline["pps"] == 23.094306
    print("baseline", baseline)
    for rule in ("replace", "higher", "agree"):
        for lag in (0, 1, 2):
            batch = [primary[rule, lag, s] for s in (42,43)]
            pct = sum(r["ratio"]-1 for r in batch)*50
            better = all(r["ratio"] > 1 and r["pps"] > primary[rule,0,r["seed"]]["pps"]
                         and r["omit_min"] > 1 for r in batch)
            reject = all(r["ratio"] < 1 for r in batch)
            label = "control" if lag == 0 else "advance" if better and pct >= 3 else "against" if reject else "open"
            print(rule,lag,*(r["pps"] for r in batch),f"{pct:+.2f}%",label)
    for name in ("pps","free_pps","double_pps"):
        print("exploratory", name, max(rows[1:],key=lambda row: row[name]))


def main():
    if not __debug__:
        raise ValueError("enable assertions")
    if sys.argv[1:] not in ([], ["--check"]):
        raise SystemExit("use --check to verify saved files, no arguments to regenerate")
    seqs = p.load()
    heads = read(seqs, HERE/"history.log")
    rows, questions = run(seqs, heads)
    assert len(rows) == 115 and len(questions) == 1150
    report(rows)
    for name, data in (("results",rows), ("questions",questions)):
        path = HERE / (name + ".csv")
        payload = p.m.csv_text(data).encode()
        if sys.argv[1:]:
            assert path.read_bytes() == payload, path
        else:
            path.write_bytes(payload)


if __name__ == "__main__":
    main()

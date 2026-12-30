"""Opportunity for expert weight reuse. No timings or approximations to the model."""
import argparse
from collections import Counter, defaultdict
import json
from pathlib import Path
import random
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from extract import EXPLORATORY, HELD, N_LAYERS, USED, load, require

BYTES = 3 * 2048 * 512 // 256 * 144
LANES, EXPERTS = 4, 256


def blocks(t, width):
    """Match the decoder's unpadded 4/2/1 traversal, before the last prompt ID."""
    require(width in (1, 2, 4), "group width")
    pos = 0
    while pos < len(t):
        size = min(width, len(t) - pos)
        if size == 3:
            size = 2
        yield t[pos:pos+size]
        pos += size


def distribute(layer):
    """Gather by expert, then verify that scattering recovers the exact slot order."""
    by_id = defaultdict(list)
    for position, ids in enumerate(layer):
        require(len(ids) == len(set(ids)) == USED and all(0 <= e < EXPERTS for e in ids),
                "invalid expert IDs")
        for rank, expert in enumerate(ids):
            by_id[expert].append((position, rank))
    work = [0] * LANES
    back = [[None] * USED for _ in layer]
    for expert, indices in sorted(by_id.items(), key=lambda p: (-len(p[1]), p[0])):
        worker = min(range(LANES), key=work.__getitem__)
        work[worker] += len(indices)
        for pos, rank in indices:
            require(back[pos][rank] is None, "duplicate output slot")
            back[pos][rank] = expert
    require(tuple(map(tuple, back)) == tuple(layer), "bad scatter")
    return Counter(map(len, by_id.values())), work


def spread(values):
    return dict(low=min(values), median=median(values), high=max(values))


def cost(t, width):
    require(t and all(len(pos) == N_LAYERS for pos in t), "invalid position count")
    selected = len(t) * USED * N_LAYERS
    hist, loads = Counter(), [0] * N_LAYERS
    longest = imbalanced = groups = 0
    worst = 1.
    expected = 0.
    for tile in blocks(t, width):
        n = len(tile)
        expected += N_LAYERS * EXPERTS * (1 - (1 - USED / EXPERTS)**n)
        for layer, ids in enumerate(zip(*tile, strict=True)):
            lengths, lanes = distribute(ids)
            require(sum(lanes) == n * USED == sum(c*k for c, k in lengths.items()), "lost work")
            hist.update(lengths)
            loads[layer] += sum(lengths.values())
            groups += 1
            critical = max(lanes)
            longest += critical
            imbalanced += critical != min(lanes)
            worst = max(worst, critical * LANES / (n*USED))
    reads = sum(loads)
    pair_reads = sum((n+1)//2 * k for n, k in hist.items())
    require(reads == sum(hist.values()) and reads <= pair_reads <= selected, "count ordering")
    saved = selected - reads
    return dict(group_width=width, selections=selected, weight_reads=reads, saved=saved,
                reduction_pct=100*saved/selected, available_bytes=selected*BYTES,
                saved_bytes=saved*BYTES, paired_only_reads=pair_reads,
                paired_only_pct=100*(selected-pair_reads)/selected,
                uniform_pct=100*(1-expected/selected), reads_per_layer=loads,
                per_layer_pct=spread([100*(1-x/(len(t)*USED)) for x in loads]),
                by_multiplicity=[hist[k] for k in range(1, 5)], layer_groups=groups,
                uneven=imbalanced, lane_ratio=longest*LANES/selected, worst_ratio=worst)


def shuffled(t):
    # Keep all 40 layers of any position together. No mixing of questions.
    rng = random.Random(20261230)
    reductions = []
    for _ in range(256):
        sample = list(t)
        rng.shuffle(sample)
        reads = sum(len(set().union(*layer)) for tile in blocks(sample, 4)
                    for layer in zip(*tile, strict=True))
        reductions.append(100*(1-reads/(len(t)*USED*N_LAYERS)))
    return spread(reductions)


def analyze(root, key):
    inputs, tail = load(root, key)
    base, pair, quad = (cost(inputs, width) for width in (1, 2, 4))
    require(base["reduction_pct"] == 0 and base["lane_ratio"] == 1
            and pair["saved"] <= quad["saved"], "bad baseline")
    return dict(positions=len(inputs), single=base, pair=pair, quad=quad,
                shuffled=shuffled(inputs), decode_positions=len(tail),
                decode_oracle=cost(tail, 4) if tail else None)


def decision(checks):
    require(set(checks) == set(HELD), "missing independent case")
    good = [c["quad"]["reduction_pct"] >= 10.0 for c in checks.values()]
    return "supported" if all(good) else "uncertain" if any(good) else "rejected"


def summarize(root, confirm=False, record=False):
    cases = HELD if confirm else EXPLORATORY
    results = {key:analyze(root, key) for key in cases}
    data = dict(bytes_per_expert=BYTES, cases=results,
                decision=decision(results) if confirm else "exploratory")
    path = root / ("confirmation.json" if confirm else "development.json")
    if record:
        with path.open("x") as out:
            print(json.dumps(data, indent=2, allow_nan=False), file=out)
    require(json.loads(path.read_text()) == data, "summary mismatch")
    return data


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root", type=Path)
    p.add_argument("--record", action="store_true")
    p.add_argument("--confirm", action="store_true")
    args = p.parse_args()
    summary = summarize(args.root, args.confirm, args.record)
    for case, c in summary["cases"].items():
        q = c["quad"]
        print(case, c["positions"], f'{q["reduction_pct"]:.3f}%', q["by_multiplicity"],
              f'{c["shuffled"]["median"]:.3f}%', q["lane_ratio"])
    print(summary["decision"])

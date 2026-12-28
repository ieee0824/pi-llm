"""Forecast consecutive *verified* tokens from causal proposals only.

Hidden outputs and targets are never used to construct the suffix index.
The future tokens in the trace are consulted only when simulating verification.
"""
from collections import Counter, defaultdict
import csv
from dataclasses import dataclass
from itertools import product
import json
import struct

from widths import HERE, PREV, PORT, m
from decisions import SKIP, load, simulate
from breakdown import winner

METHODS = ("ind", "dep", "train", "history")
CUTOFFS = tuple(range(10, 100, 10))
EMPTY = (SKIP, 0.0)


def f32(x):
    return struct.unpack("<f", struct.pack("<f", x))[0]


def result(text):
    key, score = int(text[0]), struct.unpack("!f", bytes.fromhex(text[1]))[0]
    assert (key == SKIP and score == 0) or (0 <= key < 151643 and 0 < score <= 1)
    return key, score


def read_heads(seqs, path=HERE/"drafts.log"):
    lines = iter(path.read_text().splitlines())
    assert next(lines) == "DRAFTS BEGIN"
    data = {}
    for q, seq in seqs.items():
        for j, c in enumerate(seq):
            line = next(lines)
            if c.token >= 151643:
                assert line == f"STOP {q} {j}" and j == len(seq)-1
                continue
            tag, a, b, *values = line.split()
            assert tag == "BASE" and (int(a), int(b)) == (q, j) and len(values) == 6
            first = result(values)
            if c.high:
                assert first[0] == c.head and first[1] >= f32(c.high/100)
            indep = result(values[2:]), result(values[4:])
            cond = {}
            for expected in sorted({c.copy, c.head, c.blend} - {SKIP}):
                tag, a, b, candidate, *v = next(lines).split()
                assert tag == "COND" and (int(a), int(b), int(candidate)) == (q, j, expected)
                assert len(v) == 4
                cond[expected] = result(v), result(v[2:])
            data[q, j] = first, indep, cond
    assert next(lines) == f"DRAFTS END {sum(map(len,seqs.values()))}"
    assert not list(lines)
    return data


def followers(tokens):
    for stop, token in enumerate(tokens):
        if token >= 151643:
            continue
        for k in range(2, min(stop, 8)+1):
            suffix = tuple(tokens[stop-k:stop])
            if max(suffix) >= 151643:
                break
            yield suffix, token


def select(tokens, index=None):
    if index is None:
        counts = defaultdict(Counter)
        for key, candidate in followers(tokens):
            counts[key][candidate] += 1
        index = counts
    for n in range(min(8,len(tokens)), 1, -1):
        found = index.get(tuple(tokens[-n:]))
        if found:
            top = min(found, key=lambda x: (-found[x], x))
            return top, f32(found[top]/(sum(found.values())+1))
    return EMPTY


def training_index(path):
    responses = json.loads(path.read_text())
    assert len(responses) == 320
    table = defaultdict(Counter)
    for seq in responses:
        assert 0 < len(seq) <= 112 and all(0 <= t < 151643 for t in seq[:-1])
        for key, token in followers(seq):
            table[key][token] += 1
    return table


def first_draft(draft):
    limit, p, *mode = draft.split(":")
    assert limit == "1" and len(mode) <= 1
    return (mode[0] if mode else "copy"), int(p)


@dataclass(frozen=True)
class Proposal:
    first: int
    confidence: float
    second: tuple
    third: tuple


def prepare(draft, seqs, heads, train, *, methods=METHODS, prompts=None):
    rule, cutoff = first_draft(draft)
    if prompts is None:
        prompts = {i: ids for i, _, ids in m.question_set("policy")[0]}
    assert set(prompts).issuperset(seqs)
    proposals = {mode: {} for mode in methods}
    for q, seq in seqs.items():
        prefix = prompts[q].copy()
        for j, c in enumerate(seq[:-1]):
            prefix.append(c.token)
            choice = c.choose(rule, cutoff)
            if choice == SKIP:
                continue
            top, independent, conditional = heads[q, j]
            assert choice in conditional
            confidence = top[1] if top[0] == choice and c.high >= cutoff else 0.
            for name in methods:
                if name in ("ind", "dep"):
                    second, third = independent if name == "ind" else conditional[choice]
                else:
                    table = train if name == "train" else None
                    suffix = prefix+[choice]
                    second = select(suffix, table)
                    third = select(suffix+[second[0]], table) if second != EMPTY else EMPTY
                proposals[name][q, j] = Proposal(choice, confidence, second, third)
    return proposals


@dataclass(frozen=True)
class Config:
    mode: str
    first: int
    second: int
    third: int


def configs():
    yield Config("base",0,0,0)
    for args in product(METHODS,(0,50,70,80,90),CUTOFFS,(*CUTOFFS,0)):
        yield Config(*args)


def walk(q, tokens, proposals, config, limit=128, *, trace=None):
    i = calls = extended = 0
    widths = [0, 0, 0, 0]
    hits = [0, 0, 0]
    neural = config.mode in ("ind","dep")
    p1, p2, p3 = [f32(c/100) for c in (config.first, config.second, config.third)]
    while i < len(tokens)-1:
        start, before = i, calls
        guesses = []
        room = limit - i - 2
        choice = proposals.get((q, i))
        if choice and room > 0:
            guesses.append(choice.first)
            if config.mode != "base" and room >= 2 and choice.confidence >= p1:
                calls += neural
                if choice.second[1] >= p2:
                    guesses.append(choice.second[0])
                    extended += 1
                    if room >= 3 and config.third:
                        calls += neural
                        if choice.third[1] >= p3:
                            guesses.append(choice.third[0])
        widths[len(guesses)] += 1
        i += 1
        for k, guess in enumerate(guesses):
            assert 0 <= guess < 151643
            if guess != tokens[i]:
                break
            hits[k] += 1
            i += 1
        if trace is not None:
            trace.append((start,i,len(guesses)+1,calls-before))
    assert i == len(tokens)-1 == sum(widths)+sum(hits)
    assert extended == widths[2]+widths[3]
    return (*widths, *hits, calls)


def combine(rows):
    return tuple(map(sum,zip(*rows,strict=True)))


def elapsed(row, costs, penalty):
    return sum(x*price for x, price in zip(row[:4],costs,strict=True)) + row[-1]*penalty


def stats(config, by_question, costs):
    counts = combine(by_question)
    n = sum(counts[:7])
    seconds = elapsed(counts, costs,.5)/1000
    assert n == 707
    result = dict(mode=config.mode, first=config.first, second=config.second, third=config.third,
                  w1=counts[0], w2=counts[1], w3=counts[2], w4=counts[3], hit1=counts[4],
                  hit2=counts[5], hit3=counts[6], extra_heads=counts[7], continued=n,
                  passes=sum(counts[:4]), estimated_s=round(seconds,6),
                  estimated_pps=round(n/seconds,6))
    swap = costs[:2] + costs[2:][::-1]
    for label, k, p in (("free", costs, 0), ("costly",costs,1.), ("swap34",swap,.5)):
        result[label] = round(1000*n/elapsed(counts,k,p),6)
    return result


def candidates(seqs, proposals, draft, costs):
    tokens = {q:[c.token for c in seq] for q,seq in seqs.items()}
    rule, threshold = first_draft(draft)
    base = None
    for config in configs():
        opts = proposals["dep" if config.mode == "base" else config.mode]
        per = [walk(q, ts, opts, config) for q, ts in tokens.items()]
        if config.mode == "base":
            base = per
            for seq, row in zip(seqs.values(), per, strict=True):
                assert simulate(seq, rule, threshold) == (row[0], row[1], row[4])
        r = stats(config, per, costs)
        def times(rows):
            ms = [elapsed(x, costs, .5) for x in rows]
            return [sum(ms)-u for u in ms]
        leave = [x/y for x,y in zip(times(base),times(per),strict=True)]
        r.update(leave_min=round(min(leave),6),leave_max=round(max(leave),6))
        yield r


def costs_from(path):
    with path.open() as f:
        rows = list(csv.DictReader(f))
    both = [r for r in rows if r["trial"]=="all"]
    assert [int(r["width"]) for r in both]==[1,2,3,4]
    prices = [float(r["estimated_ms"]) for r in both]
    assert min(prices) > 0
    return prices


def sensitivity(rows, path=HERE/"widths/direct.csv"):
    with path.open() as stream:
        both = [r for r in csv.DictReader(stream) if r["trial"] == "all"]
    assert [int(r["width"]) for r in both] == [1, 2, 3, 4]
    mean = [float(r["mean_ms"]) for r in both]
    median = [float(r["median_ms"]) for r in both]
    assert min(mean+median) > 0
    fused = mean.copy()
    fused[2] = (mean[1]+mean[3])/2
    for r in rows:
        counts = tuple(r[k] for k in ("w1","w2","w3","w4","extra_heads"))
        for name, prices in (("direct_mean",mean),("direct_median",median),("fused_guess",fused)):
            r[name] = round(1000*r["continued"]/elapsed(counts,prices,.5),6)


def forecast():
    seqs = load()
    d = winner(PREV/"board","policy","draft")
    assert winner(PREV/"board","kernels","port") == PORT
    table = training_index(HERE/"train.ids.json")
    extras = read_heads(seqs)
    p = prepare(d,seqs,extras,table)
    prices = costs_from(HERE/"widths/fits.csv")
    rows = list(candidates(seqs,p,d,prices))
    sensitivity(rows)
    return rows


if __name__ == "__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    print(m.csv_text(forecast()),end="")

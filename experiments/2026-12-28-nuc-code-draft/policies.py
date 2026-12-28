"""Price the existing EFI options on a harder workload, after the locked speed comparison."""
import argparse
from collections import defaultdict
from pathlib import Path

from balance import HERE, cost, cross, read
from retune import K, c


TRACE = cross.HERE / "board/coding/1-zswap-3-40-dep-80-70-70-soft-wide.log"
F1 = "1:80"


def copy_work(prompt, seq, depth, cutoff, limit):
    """CopyFirst may copy multiple tokens. The classifier fills only an empty offer."""
    assert 1 <= depth <= 3 and 2 <= len(seq) <= limit
    i = 0
    widths, hits = [0]*4, [0]*3
    tokens = [r.token for r in seq]
    trace = []
    while i < len(tokens) - 1:
        room = min(depth, limit-i-2)
        guesses = c.arrivals.copy(prompt + tokens[:i+1], room)
        if not guesses and room and seq[i].high >= cutoff:
            guesses = [seq[i].head]
        assert len(guesses) <= room
        start = i
        widths[len(guesses)] += 1
        i += 1
        for k, token in enumerate(guesses):
            assert 0 <= token < 151643
            if token != tokens[i]:
                break
            hits[k] += 1
            i += 1
        trace.append((start, i, len(guesses)+1, 0))
    assert i == len(tokens)-1 == sum(widths) + sum(hits)
    return (*widths, *hits, 0), trace


def configurations(prompts, seqs, heads, limit):
    tokens = {q:[r.token for r in seq] for q,seq in seqs.items()}

    def walk(proposals, cfg):
        for q, ids in tokens.items():
            trace = []
            counts = c.p.walk(q, ids, proposals, cfg, limit=limit, trace=trace)
            yield q, (counts, trace)

    cache = {}
    for row in read(cost.STEPS / "dev/estimates.csv"):
        name = row["draft"]
        first, cfg = c.config(name)
        assert name == c.name(first, cfg)
        if first not in cache:
            cache[first] = c.p.prepare(f"1:{first}:prefer", seqs, heads, None,
                                       methods=("ind", "dep"), prompts=prompts)
        prop = cache[first]["ind" if cfg.mode == "ind" else "dep"]
        yield name, dict(walk(prop, cfg))
    for cutoff in c.p.CUTOFFS:
        for mode in ("head", "blend"):
            prop = {}
            for q, seq in seqs.items():
                for i, step in enumerate(seq[:-1]):
                    proposal_id = step.choose(mode, cutoff)
                    if proposal_id != c.p.SKIP:
                        prop[q,i] = c.p.Proposal(proposal_id, 0., c.p.EMPTY, c.p.EMPTY)
            yield f"1:{cutoff}:{mode}", dict(walk(prop, c.p.Config("base",0,0,0)))
        for depth in (1, 2, 3):
            yield f"{depth}:{cutoff}", {
                q:copy_work(prompts[q], seq, depth, cutoff, limit) for q, seq in seqs.items()}


def verify(row, counts, visits):
    widths = counts[:4]
    assert widths == tuple(int(row[k]) for k in cost.WIDTHS)
    assert sum(i*n for i, n in enumerate(widths)) == int(row["proposed"])
    assert sum(counts[4:7]) == int(row["hits"])
    prompt, reuse = int(row["inputs"]), int(row["reuse"])
    prefill = (prompt*(prompt+1)-reuse*(reuse+1)) // 2
    assert int(row["key_visits"]) == 72 * (prefill + visits)


def choose(runs, omit=0):
    # Sum only retained questions, so even tie-breaking cannot use the held-out timing.
    def key(name):
        kept = [value for q, value in runs[name].items() if q != omit]
        assert kept and all(x > 0 for x in kept)
        return sum(kept), name != K
    return min(runs, key=key)


def removed(runs):
    assert all(group.keys() == runs[K].keys() for group in runs.values())
    for q in runs[K]:
        name = choose(runs, q)
        old, new = runs[K][q], runs[name][q]
        yield dict(task=q, choice=name, reference_ms=round(old, 6), estimated_ms=round(new, 6),
                   reduction_pct=cost.saved(old, new))


def data(source):
    qs, limit, _ = cross.prompts("coding")
    prompts = {q: ids for q, _, ids in qs}
    seqs = cross.m.decisions.recorded(source / "choices.log", TRACE, len(qs))
    heads = c.p.read_heads(seqs, source / "drafts.log")
    assert len(prompts) == 8 and limit == 192
    chosen = cross.modes(*cross.locks())["FK"]
    assert chosen == ("zswap", K, "soft", "wide")
    rows = defaultdict(list)
    for r in read(cross.HERE / "board/coding/answers.csv"):
        if r["port"] == chosen[0] and r["draft"] in (K, F1):
            assert (r["attention"], r["swiglu"]) == chosen[2:]
            rows[r["draft"], int(r["task"])].append(r)
    assert len(rows) == 16
    ref = cost.baseline({q: len(ids) for q, _, ids in c.m.question_set("policy")[0]})
    changes = cost.coefficients()
    runs, records = {}, {}
    for name, by_task in configurations(prompts, seqs, heads, limit):
        assert name not in records and by_task.keys() == prompts.keys()
        runs[name] = {}
        total_keys = 0
        for q, (counts, trace) in by_task.items():
            visits = sum(cost.keys(len(prompts[q]), i, w) for i, _, w, _ in trace)
            assert sum(counts[:7]) == len(seqs[q])-1
            if name in (K, F1):
                assert [r["trial"] for r in rows[name, q]] == ["1", "2"]
                for row in rows[name, q]:
                    verify(row, counts, visits)
            runs[name][q] = cost.weigh(counts, visits, ref, changes).elapsed(1., .5)
            total_keys += visits
        n = c.p.combine(x[0] for x in by_task.values())
        positions = sum(i*v for i, v in enumerate(n[:4], 1))
        records[name] = dict(draft=name, w1=n[0], w2=n[1], w3=n[2], w4=n[3],
                             passes=sum(n[:4]), positions=positions, hits=sum(n[4:7]),
                             extra_heads=n[-1], keys=total_keys)
    assert len(records) == 8109 + 45
    return runs, records


def report(source):
    runs, records = data(source)
    totals = {d:sum(by_task.values()) for d, by_task in runs.items()}
    summary = {r["draft"]:r for r in read(cross.HERE / "board/coding/summary.csv")
               if r["trial"] == "all" and r["port"] == "zswap"}
    validation = []
    for name in (F1, K):
        measured = 500 * float(summary[name]["decode_s"])
        validation.append(dict(draft=name, observed_ms=round(measured,6),
                               estimated_ms=round(totals[name],6),
                               error_pct=round(100*(totals[name]/measured-1),6)))
    actual = summary[K]
    base = int(actual["output_continued"]) / float(actual["decode_s"])
    old = totals[K]
    for name, entry in records.items():
        entry.update(ms=round(totals[name],6), reduction_pct=cost.saved(old, totals[name]),
                     scaled_output_ps=round(base*old/totals[name],6))
    best = choose(runs)
    loo = sum(runs[choose(runs, q)][q] for q in runs[K])
    result = dict(draft=best, measured_output_ps=round(base,6),
                  needed_pct=round(100*(1-base/25),6), best_pct=cost.saved(old,totals[best]),
                  estimated_output_ps=round(base*old/totals[best],6),
                  omitted_pct=cost.saved(old,loo), omitted_output_ps=round(base*old/loo,6),
                  eligible=int(totals[best] <= .97*old and loo <= .99*old))
    return dict(validation=validation, grid=records.values(), omitted=removed(runs), selection=[result])


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, help="empty directory to write new tables instead of comparing")
    parser.add_argument("--source", type=Path, default=HERE, help="directory of choices.log and drafts.log")
    args = parser.parse_args()
    if not __debug__:
        raise ValueError("enable assertions")
    for name, rows in report(args.source).items():
        data_bytes = cross.m.csv_text(rows).encode()
        path = (args.out or HERE) / (name + ".csv")
        if args.out:
            with path.open("xb") as out:
                out.write(data_bytes)
        else:
            assert path.read_bytes() == data_bytes, path
        print(name, len(data_bytes.splitlines())-1)

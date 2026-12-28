"""One row per study and setting. Never pool separate workloads or firmware runs."""
from collections import defaultdict
import csv
from decimal import Decimal
import sys

import throughput as speed


def rows(root=speed.ROOT):
    grouped = defaultdict(dict)
    for key, q, trial, data in speed.samples(root):
        assert (trial, q) not in grouped[key]
        grouped[key][trial, q] = data
    tasks = {}
    for key, values in grouped.items():
        study, stage, workers, port, draft, attention, swiglu = key
        questions = sorted(q for t, q in values if t == 1)
        assert questions and questions == sorted(q for t, q in values if t == 2)
        assert tasks.setdefault((study, stage), questions) == questions
        by_trial = [speed.totals([values[t, q] for q in questions]) for t in (1, 2)]
        pooled = speed.totals(list(values.values()))
        if stage == "history":
            assert (pooled["continued"], pooled["visible"]) == (948, 924)
            assert all((x["continued"], x["visible"]) == (474, 462) for x in by_trial)
        # Much faster prompts should not silently change their weight.
        assert len(questions) > 1
        omitted = [speed.totals([r for (t, q), r in values.items() if q != skip])
                   for skip in questions]
        margin = lambda k: Decimal(pooled[k])/25 - pooled["seconds"]
        def fixed(x):
            return f"{x:.6f}" if isinstance(x, Decimal) else x
        item = dict(study=study, stage=stage, workers=workers, port=port, draft=draft,
                    attention=attention, swiglu=swiglu, **pooled,
                    pred_1=by_trial[0]["predictions_per_s"], pred_2=by_trial[1]["predictions_per_s"],
                    out_1=by_trial[0]["tokens_per_s"], out_2=by_trial[1]["tokens_per_s"],
                    out_loo_min=min(r["tokens_per_s"] for r in omitted),
                    out_loo_max=max(r["tokens_per_s"] for r in omitted),
                    pred_margin_s=margin("continued"), out_margin_s=margin("visible"))
        yield {name:fixed(value) for name,value in item.items()}


if __name__ == "__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    results = list(rows())
    w = csv.DictWriter(sys.stdout, fieldnames=results[0], lineterminator="\n")
    w.writeheader()
    w.writerows(results)

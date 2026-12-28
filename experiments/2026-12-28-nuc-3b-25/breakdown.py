"""Account separately for work per pass and time per pass, using verified tables."""
import argparse
import csv
from pathlib import Path

from measure import HERE, MATRIX_BYTES, OLD, ONE, K4, csv_text


def read(root, stage):
    with (root / stage / "summary.csv").open() as f:
        return list(csv.DictReader(f))


def per_pass(rows):
    for r in rows:
        n = int(r["continued"])
        visible = int(r["output_continued"])
        steps = int(r["passes"])
        t = float(r["decode_s"])
        assert steps + int(r["hits"]) == n and steps == int(r["single"]) + int(r["double"])
        assert n >= visible > 0 and t > 0
        assert abs(n/t - float(r["pps"])) < 1e-5
        assert abs(visible/t - float(r["output_ps"])) < 1e-5
        def norm(v):
            return round(v, 6)
        keys = ("port", "draft", "kernel", "trial", "continued", "output_continued", "passes")
        converted = {k: r[k] for k in keys}
        yield dict(**converted, per_pass=norm(n/steps), ms=norm(t*1000/steps),
                   pps=r["pps"], output_ps=r["output_ps"], logical_GBs=r["logical_GBs"],
                   max_ms25=norm(40*n/steps), max_ms25_output=norm(40*visible/steps),
                   need_GBs=norm(MATRIX_BYTES/1e9*steps*25/n),
                   need_GBs_output=norm(MATRIX_BYTES/1e9*steps*25/visible),
                   spare_s=norm(n/25-t), spare_s_output=norm(visible/25-t))


def winner(root, stage, field):
    options = [r for r in read(root, stage) if r["trial"] == "all"]
    return max(options, key=lambda r: float(r["pps"]))[field]


def cost_bounds(root):
    import bounds
    p = winner(root, "kernels", "port")
    def pick(stage, draft):
        row, = [r for r in read(root, stage)
                if (r["port"],r["draft"],r["kernel"],r["trial"]) == (p,draft,K4,"all")]
        return row
    a = pick("controls", ONE)
    b = pick("kernels", OLD)
    assert a["continued"] == b["continued"]
    t1 = float(a["decode_s"])*1000/int(a["continued"])
    t2 = (float(b["decode_s"])*1000-t1*int(b["single"]))/int(b["double"])
    return bounds.table(t1,t2)


def interaction(root):
    p = winner(root, "kernels", "port")
    d = winner(root, "policy", "draft")
    for trial in ("1", "2", "all"):
        data = {(r["port"], r["draft"]): r for r in read(root, "fresh")
                if r["kernel"] == K4 and r["trial"] == trial}
        keys = [("mix", OLD), (p, OLD), ("mix", d), (p, d), ("mix", ONE), (p, ONE)]
        for field in ("continued", "output_continued", "answers"):
            assert len({data[k][field] for k in keys}) == 1
        for field in ("pps", "output_ps", "full_output_ps"):
            base, new_kernel, new_draft, combined, single_base, single_new = (
                float(data[k][field]) for k in keys)
            yield dict(port=p, draft=d, trial=trial, rate=field,
                       kernel=round(new_kernel/base, 6), draft_only=round(new_draft/base, 6),
                       joint=round(combined/base, 6),
                       interaction=round(combined*base/(new_kernel*new_draft), 6),
                       single_kernel=round(single_new/single_base, 6),
                       new_draft_over_single=round(combined/single_new, 6))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("stage", choices=["kernels","controls","policy","fresh","history","interaction","bounds"])
    parser.add_argument("--root", type=Path, default=HERE/"board")
    a = parser.parse_args()
    if not __debug__:
        raise ValueError("enable assertions")
    if a.stage == "interaction":
        rows = interaction(a.root)
    elif a.stage == "bounds":
        rows = cost_bounds(a.root)
    else:
        rows = per_pass(read(a.root, a.stage))
    print(csv_text(rows), end="")


if __name__ == "__main__":
    main()

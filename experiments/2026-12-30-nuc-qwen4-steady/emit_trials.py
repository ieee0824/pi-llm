"""Isolate BF16 conversion and the existing one-line ACK overlap on an EMIT guest."""
import argparse
from pathlib import Path
import re
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import steady_study as t
from steady_study import d, s, q8, require, terminal


def modes(a, b):
    names = (a, b, "tx-"+a, "tx-"+b)
    require(a.replace(t.ORIGINAL, "bc-du16-tvfast") == b and a != b, "BF16 pair")
    for old,new in zip(names[:2],names[2:],strict=True):
        require(terminal.EMIT_PLANS.get(new) == old, "unknown transmission mode")
    return names


def ready(q):
    s.prepare.ready(q)
    for flag in ("LINE","STRIDE","EMIT"):
        q.ask("Q4 "+flag, "Q4 "+flag+" 1")


def validate(r, counts):
    sent, early, total, pending = counts
    require(all(type(n)==int and n >= 0 for n in counts) and
            sent == len(r["tokens"]) and 0 <= early < sent and
            0 <= pending <= total and total > 0 and bool(pending)==bool(early),
            "delivery accounting")
    require(r["mode"] in terminal.EMIT_PLANS or early == 0, "unexpected overlap")


def observe(q, r, replay):
    s.observe(q, r, replay)
    line = q.ask("Q4 EMIT LAST")
    require(re.fullmatch(r"Q4 EMIT LAST(?: [0-9]+){4}", line), "delivery reply")
    counts = list(map(int, line.split()[3:]))
    validate(r, counts)
    if replay:
        require(r["emit"] == counts, "delivery capture")
    else:
        r["emit"] = counts


def schedule(names):
    active = None
    for turn, group in enumerate(d.orders(names)):
        for mode in group:
            config = mode, d.METHOD
            if config != active:
                yield q8.Trial("prime", config, 0, "cold")
                active = config
            yield q8.Trial("dedup", config, turn, "hit")


def delivery(rows):
    fields = {}
    for name in ("send_ms", "pending_ms"):
        index = 2 if name == "send_ms" else 3
        fields[name] = d.spread([r["emit"][index]*1000/(r["hz"]*r["emit"][0]) for r in rows])
    fields["sent"] = sum(r["emit"][0] for r in rows)
    fields["early"] = sum(r["emit"][1] for r in rows)
    return fields


def compare(x, y, groups, results, key):
    left, right = (results[m]["values"] for m in (x,y))
    gain = 100*(right["tps"]["median"]/left["tps"]["median"]-1)
    pairs = list(zip(groups[x],groups[y],strict=True))
    require(len(pairs)==4 and all(a["iteration"]==b["iteration"] for a,b in pairs),
            "not a paired measurement")
    wins = sum(b["tps"]>a["tps"] for a,b in pairs)
    losses = sum(b["tps"]<a["tps"] for a,b in pairs)
    reduction = left[key]["median"]-right[key]["median"]
    return dict(before=x, after=y, metric=key, ms_saved=reduction, gain_pct=gain,
                wins=wins, losses=losses, supported=gain>=0.3 and wins>=3 and reduction>0,
                contrary=gain<=-0.3 and losses>=3)


def select(names, results):
    eligible = [k for k in names[1:] if results[k]["improved"]]
    if not eligible:
        return names[0]
    speed = {k: results[k]["values"]["tps"]["median"] for k in eligible}
    floor = 0.999 * max(speed.values())
    return next(k for k in eligible if speed[k]>=floor)


def run(root, live=False, raw=False):
    require(not live or raw, "raw record required on the board")
    names = modes(*t.controls())
    s.prepare.run(root)
    folder = root/"emit"
    if live:
        folder.mkdir()
    rows, meta = s.gather(folder, "dedup", schedule(names), live, raw, setup=ready, observer=observe)
    data = d.summarize(rows, meta, "dedup", names, base=names[0])
    results = data["results"]
    groups = {}
    for name in names:
        timed = [r for r in rows if not r["audit"] and r["case"]=="dedup" and r["mode"]==name]
        groups[name] = timed
        results[name]["values"].update(delivery(timed))
    a,b,c,f = names
    data["chosen"] = select(names, results)
    data["pairs"] = [compare(x,y,groups,results,k) for x,y,k in
                     ((a,b,"post_bf16_ms"),(c,f,"post_bf16_ms"),
                      (a,c,"send_ms"),(b,f,"send_ms"))]
    q8.verify_summary(folder/"dedup",data,live)
    return data


if __name__ == "__main__":
    import json
    p = argparse.ArgumentParser(description=__doc__,allow_abbrev=False)
    p.add_argument("root",type=Path)
    p.add_argument("--run",action="store_true")
    p.add_argument("--raw",action="store_true")
    a = p.parse_args()
    print(json.dumps(run(a.root,a.run,a.raw),indent=2))

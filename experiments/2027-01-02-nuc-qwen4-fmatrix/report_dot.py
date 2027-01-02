"""Validate and summarize the saved paired measurements, without hardware or weights."""
import argparse
import hashlib
import json
from pathlib import Path
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from plan import (DEV, FRESH, MICRO_ROWS, MODES, check_series, choose, compare_identity, metrics,
                  order, require, validate_micro)

EFI = "6854fc1876207aa7a6bd74d140f1e1791f0fd849cce110cffed1410a385b7372"
PAGES = "25d21a9846382e1c7f9e03380b77a3f4a8baa74bda668897847528d5e5487ce5"


def distribution(xs):
    items = list(xs)
    return [round(f(items), 6) for f in (median, min, max)]


def micro(rows):
    require([(r["trial"], r["mode"]) for r in rows] == list(order()), "micro schedule")
    for r in rows:
        validate_micro(r)
    elapsed = {m: [r["shape"][2] * 1e6 / (4*r["hz"]) for r in rows if r["mode"] == m]
               for m in MODES}
    return {str(m): dict(us=distribution(t),
                         change_pct=round((median(t)/median(elapsed[0])-1)*100, 5),
                         wins=sum(x < a for x, a in zip(t, elapsed[0], strict=True)),
                         effective_GBs=round(MICRO_ROWS[2]*2176/1e3/median(t), 4))
            for m, t in elapsed.items()}


def summarize(rows):
    cols = metrics(rows[0]).keys()
    return {str(m): {k: distribution(metrics(r)[k] for r in rows
                                     if not r["audit"] and r["variant"] == m)
                     for k in cols} for m in sorted({r["variant"] for r in rows})}


def adjacent(rows):
    timed = [r for r in rows if not r["audit"]]
    result = []
    for i in range(0, len(timed), 2):
        a, b = sorted(timed[i:i+2], key=lambda r: r["variant"])
        require(a["variant"] == 0 and b["variant"] != 0 and a["round"] == b["round"], "bad pair")
        u, v = metrics(a), metrics(b)
        result.append({key: (v[key]/u[key]-1)*100 for key in u})
    return result


def compare(pairs):
    return {k: dict(change_pct=distribution(p[k] for p in pairs),
                    wins=sum((p[k] > 0 if k == "tps" else p[k] < 0) for p in pairs),
                    pairs=len(pairs)) for k in pairs[0]}


def dot_instructions(row):
    # Static projection of the measured path counts onto the EFI disassembly.
    # Only VNNI instructions consuming weights, excluding bias computation.
    full, split, fallback = row["dot"]
    require(row["variant"] == 1 and all(n % 8 == 0 for n in row["dot"]),
            "expected full eight-row tiles")
    n = row["predictions"] - 1
    base = (full + split + fallback) // 8 * 4
    byte = fallback // 8 * 4
    word = (full + split) // 8 * 8
    return dict(control=base/n, byte=round(byte/n, 3), word=round(word/n, 3),
                packed=round((byte+word)/n, 3))


def report(data):
    require(data["efi"] == EFI and data["pages"] == PAGES, "unexpected binary or weights")
    samples = data["samples"]
    require(set(samples) == {DEV, *FRESH}, "primary comparison coverage")
    dev = samples[DEV]
    winner, wins, passed = choose(dev)
    result = dict(micro=micro(data["micro"]), winner=winner, dev_wins=wins, dev_pass=passed,
                  development=summarize(dev), fresh={})
    dot = dev[1]["dot"]
    result["digit_percent"] = [round(n*100 / sum(dot), 6) for n in dot]
    result["estimated_vnni_per_step"] = {DEV: dot_instructions(dev[1])}
    short = []
    for name in FRESH:
        rows = samples[name]
        check_series(rows, name, winner)
        pairs = adjacent(rows)
        result["fresh"][name] = dict(measures=summarize(rows), paired=compare(pairs))
        if name != "routes":
            short.extend(pairs)
    result["short"] = combined = compare(short)
    require(len(short) == 8, "short pair count")
    target = combined["target_ms"]
    result["supported"] = (passed and target["wins"] >= 6 and target["change_pct"][0] <= -1
                           and combined["tps"]["change_pct"][0] > 0)
    all_rows = [r for name in (DEV, *FRESH) for r in samples[name]]
    extra = data["packed"]
    require(set(extra) == (set() if winner == 1 else set(FRESH)), "packed comparison coverage")
    result["packed"] = {}
    packed_short = []
    for name in FRESH:
        rows = samples[name] if winner == 1 else extra[name]
        check_series(rows, name, 1)
        compare_identity(samples[name][0], rows[0])
        coverage = rows[1]["dot"]
        result["estimated_vnni_per_step"][name] = dot_instructions(rows[1])
        pairs = adjacent(rows)
        if name != "routes":
            packed_short.extend(pairs)
        result["packed"][name] = dict(measures=summarize(rows), paired=compare(pairs),
                                     digit_percent=[round(n*100/sum(coverage), 6) for n in coverage])
        if winner != 1:
            all_rows.extend(rows)
    result["packed_short"] = compare(packed_short)
    result["totals"] = dict(calls=len(all_rows), predictions=sum(r["predictions"] for r in all_rows),
                            audited_predictions=sum(r["predictions"] for r in all_rows if r["audit"]),
                            guards=sum(sum(r["stats"]["restored"]) for r in all_rows))
    return result


def load(path):
    return json.loads(path.read_text())


def read_case(folder):
    rows = load(folder/"samples.json")
    raw = (folder/"first.f32").read_bytes()
    require(len(raw) == 4*248320 and hashlib.sha256(raw).hexdigest() == rows[0]["first"],
            "stored first prediction does not match " + folder.name)
    return rows


def read_runs(folder):
    for file, line in [("vm.log", f"Q4_DOT_VM_OK both {EFI}"), ("boot.log", f"Q4_VM_OK {EFI}"),
                       ("chunks.log", f"491 pages 32897838496 bytes {PAGES}")]:
        require(line in (folder/file).read_text().splitlines(), "missing check " + file)
    switch = (folder/"board.log").read_text().splitlines()
    require(f"Q4 BATCH candidate {EFI}" in switch and switch[-1].startswith("Q4_SWITCH_OK "),
            "different guest or incomplete handoff")
    require("Q4 STATUS 1 1 491 491 32897838496 32897838496 1 0" in
            (folder/"transfer.log").read_text().splitlines(), "missing complete transfer")
    samples = {name: read_case(folder/name) for name in (DEV, *FRESH)}
    packed = ({} if choose(samples[DEV])[0] == 1 else
              {name: read_case(folder/"packed"/name) for name in FRESH})
    return dict(efi=EFI, pages=PAGES, micro=load(folder/"micro.json"), samples=samples, packed=packed)


def main():
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("--from-runs", type=Path)
    p.add_argument("--output", type=Path)
    args = p.parse_args()
    require((args.from_runs is None) == (args.output is None), "use both options")
    data = read_runs(args.from_runs) if args.from_runs else load(HERE/"board.json")
    result = report(data)
    if args.output:
        with args.output.open("x") as f:
            # One request per line, with no model text, ownership IDs or paths.
            f.write('{"efi": "' + EFI + '", "pages": "' + PAGES + '",\n"micro": [\n')
            fmt = lambda rows: ",\n".join(json.dumps(r, separators=(",", ":"), allow_nan=False)
                                         for r in rows)
            f.write(fmt(data["micro"]) + '\n]')
            for section in ("samples", "packed"):
                f.write(',\n' + json.dumps(section) + ': {\n')
                f.write(",\n".join(json.dumps(k)+": [\n"+fmt(v)+"\n]" for k, v in data[section].items()))
                f.write("\n}")
            f.write("\n}\n")
        require(load(args.output) == data, "export changed the measurements")
    print(json.dumps(result, indent=2, allow_nan=False))


if __name__ == "__main__":
    main()

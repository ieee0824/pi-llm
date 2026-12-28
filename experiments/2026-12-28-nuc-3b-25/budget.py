"""Budget using prior traces only. No timing or external resources."""
import csv
from pathlib import Path

HERE = Path(__file__).resolve().parent
BOARD = HERE.parent / "2026-12-27-nuc-ports/board"


def records(name):
    with (BOARD/name).open() as f:
        return list(csv.DictReader(f))


def run():
    fit, = [x for x in records("threshold/fits.csv") if x["development"] == "all"]
    t1,t2 = (float(fit[k])/1000 for k in ("single_ms","double_ms"))
    rows = [x for x in records("history/history.csv") if x["kernel"].endswith("pool4") and x["port"]=="mix"]
    assert len(rows) == 24 and len(set(r["digest"] for r in rows)) == 12
    assert all(int(r["n"]) < 192 for r in rows)
    steps = [int(r["n"])-1 for r in rows]
    singles = sum(steps) - sum(int(r["hits"])+int(r["proposed"]) for r in rows)
    doubles = sum(int(r["proposed"]) for r in rows)
    total = sum(float(r["decode"]) for r in rows)
    assert (singles,doubles,sum(steps)) == (298,350,948)
    print("history", sum(steps), "continued,", round(total,6), "seconds")
    # Read each group's 32 x 4 bits plus FP32 scale once per verification.
    weights = (36*((2560+2048+22016)*2048+2048*11008) + 151936*2048)*20//32
    passes = singles+doubles
    for eos in (True,False):
        count = sum(steps) - (0 if eos else len(steps))
        budget = count/25
        print(f"eos={eos} count={count} measured_pps={count/total:.6f} target_s={budget:.4f}",
              f"cut_pct={100*(1-budget/total):.4f} speedup={total/budget:.6f}",
              f"pass_ms={1000*budget/passes:.4f}",
              f"logical_GBs={passes*weights/budget/1e9:.4f}")
    print(f"weights_per_pass={weights} logical_GBs={passes*weights/total/1e9:.4f}")
    d1 = sum(n%2 for n in steps)
    d2 = sum(n//2 for n in steps)
    for name,a,b in (("current",singles,doubles),("perfect_pairs",d1,d2)):
        cost = a*t1+b*t2
        print(f"{name} single={a} double={b} estimate_s={cost:.6f} estimate_pps={sum(steps)/cost:.6f}")
    for s in (60,57,55,52,50,48):
        print(f"single_ms={s} double_ms_at_25={(sum(steps)*40-s*singles)/doubles:.4f}")


if __name__ == "__main__":
    run()

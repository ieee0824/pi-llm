"""Compare each direction separately, then pool the six timed observations."""
from argparse import ArgumentParser
from pathlib import Path
from statistics import median
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
import board_share as lab
from board_share import session, check, PANELS, ORDER
from rated import frequency, columns, spread, vocab
from mix import mix


def used(name, column):
    # The unchanged widths of a split 64-row program are diagnostic only.
    return (not name.startswith(("ratedinner","ratedouter")) or
            PANELS[name].split(",")[column]=="4")


def fixed_clock(runs):
    lo, _, hi, _, missing = frequency(runs)
    return lo==hi and not missing


def paired(h):
    check(tuple(r[1] for r in h.runs)==ORDER and h.last==len(ORDER)==24,
          "need the complete two-direction chain")
    check(len(h.rates)==24 and all(r and r["name"]==("stock" if name=="base" else "rated")
                                  for name,r in zip(ORDER,h.rates)), "missing rate evidence")
    cpu = list(zip(*(t for t,_,_ in h.runs[0][2][1:])))
    check(len(cpu)==4 and all(len(t)==3 for t in cpu), "CPU samples")
    table = {name:[r for r in h.runs if r[1]==name] for name in PANELS}
    return cpu, table


def summarize(h):
    cpu, table = paired(h)
    print(f"submissions={len(h.runs)} dispatches={28*len(h.runs)} "
          f"scores={session.SCORES*len(h.runs)} restores={sum(r['name']=='rated' for r in h.rates)}")
    print("CPU4_ms_1..4", " ".join(map(spread,cpu)))
    print("Required_weight_GB_s", " ".join(f"{vocab.WEIGHTS/median(c)/1e6:.4f}" for c in cpu))
    for kind in ("base","rated"):
        group = [r for r in h.runs if (r[1]=="base")== (kind=="base")]
        low,avg,high,n,miss = frequency(group)
        print(f"{kind} MHz={low*50/3:.2f},{avg*50/3:.2f},{high*50/3:.2f} samples={n} missing={miss}")
    ref = table["rated"]
    best = {}
    for name, group in table.items():
        check(len(group)==2,"unpaired")
        a,b = group
        low,avg,high,n,miss = frequency(group)
        print(f"mode={name} ids={a[0]},{b[0]} panels={PANELS[name]} "
              f"MHz={low*50/3:.2f},{avg*50/3:.2f},{high*50/3:.2f} samples={n} missing={miss}")
        for i, samples in enumerate(cpu):
            first, second = [columns(r)[i] for r in group]
            both = first+second
            visits = median(first),median(second)
            deltas = [100*(1-t/median(columns(ref[j])[i])) for j,t in enumerate(visits)]
            comparable = name!="base" and used(name,i) and fixed_clock(group+ref)
            better = comparable and min(deltas)>=3
            faster = comparable and max(visits)<median(samples)
            print(f"  width={i+1} ms={spread(both)} first={visits[0]:.4f} second={visits[1]:.4f} "
                  f"weight_GB_s={vocab.WEIGHTS/median(both)/1e6:.3f} "
                  f"vs_rated_pct={deltas[0]:.4f},{deltas[1]:.4f} "
                  f"cpu_ms_saved={median(samples)-median(both):.4f} "
                  f"cpu_time_over_gpu={median(samples)/median(both):.4f} "
                  f"eligible={int(comparable)} both_ge_3pct={int(better)} both_faster_CPU4={int(faster)}")
            if comparable and (i not in best or visits[0]<best[i][0]):
                best[i] = (*visits,name)
    if len(best)!=4:
        print("not enough matched clocks for mix")
        return
    picked = [best[i] for i in range(4)]
    print("first_direction_picks",",".join(x[2] for x in picked))
    for corpus in ("coding","history"):
        weights = mix(corpus)
        total = sum(weights)
        def avg(t):
            return sum(c*w for c,w in zip(t,weights,strict=True))/total
        baseline = list(map(median,cpu))
        gpu = [x[1] for x in picked]
        dispatch = [i for i in range(4) if picked[i][0]<baseline[i]]
        routes = [v if i in dispatch else baseline[i] for i,v in enumerate(gpu)]
        calls = sum(weights[i] for i in dispatch)
        saving = (avg(baseline)-avg(routes))*total
        margin = f"{saving/calls:.6f}" if calls else "NA"
        print(f"mix={corpus} widths={','.join(map(str,weights))} calls={total} "
              f"cpu_ms={avg(baseline):.6f} gpu_repeat_ms={avg(gpu):.6f} "
              f"offload_widths={','.join(str(i+1) for i in dispatch) or 'none'} "
              f"gpu_calls={calls} mixed_ms={avg(routes):.6f} "
              f"saved_total_ms={saving:.5f} per_offload_ms={margin}")


if __name__ == "__main__":
    p = ArgumentParser(description=__doc__)
    p.add_argument("logs", type=Path, nargs="+")
    summarize(session.read_logs(p.parse_args().logs, lab.History))

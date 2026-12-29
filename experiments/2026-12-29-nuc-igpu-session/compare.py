"""Summarize the preplanned first 10 submissions. Further audits are separate."""
from pathlib import Path
import sys
from statistics import median

sys.path.insert(0, str(Path(__file__).resolve().parent))
from session import HERE, MAX, LIMITS, SCORES, History, check, replay

PLAN = ["base", "low", "base", "low", "one", "two", "two", "one", "low", "base"]


def spread(t):
    return f"{median(t):.4f}[{min(t):.4f},{max(t):.4f}]"


def summary(h):
    check([x[1] for x in h.runs] == PLAN and h.last == 10 and not h.finished, "different plan")
    check([x[0] for x in h.runs] == list(range(1, 11)), "missing results")
    samples = sum(int(r[4]["count"]) for r in h.runs)
    missing = sum(int(r[4]["missing"]) for r in h.runs)
    low = min(int(r[4]["low"]) for r in h.runs if int(r[4]["count"]))
    high = max(int(r[4]["high"]) for r in h.runs if int(r[4]["count"]))
    print(f"connections=2 uploads=1 submissions=10 intervals={28*10} slots={52*10} "
          f"scores={SCORES*10} samples={samples} missing={missing} "
          f"observed_MHz={low*50/3:.2f}..{high*50/3:.2f} "
          f"wall_ms={spread([r[3] for r in h.runs])}")
    print(f"retained_controls_B={(3+10)*393216} at_limit_B={(3+MAX)*393216} common_data_B=250118144")
    cpu = list(zip(*(cpu for cpu, _, _ in h.runs[0][2][1:])))
    print("CPU4_measured_once_ms", " ".join(spread(t) for t in cpu))
    groups = []
    # First connection establishes the round-trip. The balanced order is
    # IDs 3..10 only. Replayed CPU timings never add CPU observations.
    for preset in ("base", "low", "one", "two"):
        selected = [r for r in h.runs[2:] if r[1] == preset]
        check(len(selected) == 2 and selected[0][0]+selected[1][0] == 13, "not mirrored")
        times = list(zip(*([solo[0], batch[2], batch[3], batch[4]]
                           for r in selected for _, solo, batch in r[2][1:])))
        groups.append([median(t) for t in times])
        print(f"limit={LIMITS[preset]} ids={selected[0][0]},{selected[1][0]} "
              "n=6 GPU_ms_1..4=" + " ".join(spread(t) for t in times))
    print("max_to_min_pct_1..4", " ".join(f"{100*(max(t)/min(t)-1):.4f}" for t in zip(*groups)))
    print("base_vs_CPU4_time_1..4", " ".join(f"{v/median(c):.4f}" for v,c in zip(groups[0], cpu)))
    for n in (2, 3, 4):
        ratios = [sum(solo[:n])/batch[n] for r in h.runs[2:]
                  for _, solo, batch in r[2][1:]]
        print(f"n={n} pairs={len(ratios)} solo_sum_over_fused={spread(ratios)}")


def pair(first, second):
    h = History()
    replay(first, h)
    check(h.last == 2 and len(h.runs) == 2 and first.count("SEND head ") == 1, "first boot")
    replay(second, h)
    check("SEND " not in second and first.endswith("DETACHED\n")
          and second.endswith("DETACHED\n"), "not a resume")
    return h


if __name__ == "__main__":
    summary(pair(*[(HERE/f"board-13{c}.log").read_text() for c in "ab"]))

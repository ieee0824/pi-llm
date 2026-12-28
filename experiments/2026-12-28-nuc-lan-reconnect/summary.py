"""Read the recorded measurements only. Do not connect to a NUC."""
import csv
from pathlib import Path
from statistics import median
from check import check, verify

HERE = Path(__file__).resolve().parent


def main():
    with (HERE/"setup.csv").open() as f:
        runs = list(csv.DictReader(f))
    check([int(r["run"]) for r in runs] == list(range(1, 9)), "missing runs")
    check("".join(r["condition"] for r in runs) == "ABBABAAB", "unexpected order")
    for row in runs:
        k, p, t = (int(row[name+"_ns"]) for name in ("kernel", "port", "total"))
        check(min(k, p) >= 0 and k+p == t, "inconsistent times")
    for condition in ("A", "B"):
        for metric in ("kernel", "port", "total"):
            ms = [int(r[metric+"_ns"])/1e6 for r in runs if r["condition"] == condition]
            print(condition, metric, f"median={median(ms):.6f} ms interval={min(ms):.6f}..{max(ms):.6f}")
    a, b = ([int(r["total_ns"]) for r in runs if r["condition"] == cond] for cond in "AB")
    check(median(a)-median(b) > 1e9 and min(a) > max(b), "adoption condition unmet")
    for name in ("warm", "combined"):
        verify(HERE/(name+".json"))


if __name__ == "__main__":
    main()

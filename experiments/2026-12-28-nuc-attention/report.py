"""Recompute the alternating pairs and verify arithmetic/ISA checks."""
import csv
import sys
from pathlib import Path
from statistics import median

HERE = Path(__file__).resolve().parent


def host(path):
    with path.open() as f:
        rows = list(csv.DictReader(f))
    assert len(rows) == 64
    writer = csv.writer(sys.stdout, lineterminator="\n")
    writer.writerow(["keys", "measure", "min", "median", "max"])
    offset = 0
    for n in [128, 192, 256, 1024]:
        results = {"original": [], "sse": [], "paired_ratio": []}
        for i in range(8):
            for j in range(2):
                r = rows[offset]
                offset += 1
                name = ("original", "sse")[(i + j) % 2]
                assert (r["version"], int(r["pass"]), int(r["order"])) == (name, i + 1, j)
                assert int(r["keys"]) == n and int(r["repeats"]) == (8191 + n) // n
                ns = int(r["elapsed_ns"]) / (n * int(r["repeats"]))
                assert ns > 0 and abs(ns - float(r["ns_per_key"])) <= 0.0000501
                results[name].append(ns)
            results["paired_ratio"].append(results["original"][-1] / results["sse"][-1])
        for name, vals in results.items():
            writer.writerow([n, name, *(f"{f(vals):.4f}" for f in (min, median, max))])


def verify(folder):
    assert "SSE2 outputs=131072 normalized=509152 OK" in (folder/"host.log").read_text().splitlines()
    for name, passes in [("bochs", 3), ("seeded", 1), ("soft", 3), ("seed-soft", 1)]:
        lines = (folder/(name+".log")).read_text().splitlines()
        assert lines.count("PASS") == passes and lines.count("QUIT -> BYE") == passes
        suffix = " SOFT 131072 509152 4096" if "soft" in name else ""
        assert lines.count("VNNICHECK -> VNNICHECK 72 61824 ATTENTION 131072 509152 128" + suffix) == 1
        assert lines.count("VNNICHECK -> ERROR vnni unavailable") == passes - 1
        states = [r for r in lines if r.startswith("VSTATE -> ")]
        assert len(states) == passes * 3
        expected = ("231 231 228 2688" if name.startswith("seed") else "1 231 4 832")
        assert states[0].endswith(" " + expected)
        for i in range(0, len(states), 3):
            assert len(set(states[i:i+3])) == 1
    host(folder/"host.csv")


if __name__ == "__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    verify(Path(sys.argv[1]) if len(sys.argv) > 1 else HERE)

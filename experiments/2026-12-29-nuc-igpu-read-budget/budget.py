"""Check the fixed QW41 C and earlier UEFI wire logs. Never write model data."""
import argparse
import hashlib
import math
from pathlib import Path
from statistics import median
import subprocess
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-29-nuc-igpu-session"))
from session import vocab, read_logs, check, HERE as LAB
import tile
import compare

CODES = 151936 * 1024
SCALES = 151936 * 256
TOTAL = CODES + SCALES
PANELS = 9496


def times():
    h = read_logs([LAB / "board-13a.log", LAB / "board-13b.log"])
    check([r[1] for r in h.runs] == compare.PLAN and h.last == 10, "old plan")
    cpu = list(zip(*(c for c, _, _ in h.runs[0][2][1:])))
    gpu = list(zip(*([solo[0], batch[2], batch[3], batch[4]]
                     for r in h.runs[2:] if r[1] == "base" for _, solo, batch in r[2][1:])))
    check(len(cpu[0]) == 3 and len(gpu[0]) == 6, "reference sample counts")
    return [(median(cpu[w]), median(gpu[w])) for w in (0, 3)]


def measure(exe):
    check(vocab.WEIGHTS == TOTAL, "different format")
    with tile.MODEL.open("rb") as model:
        check(hashlib.file_digest(model, "sha256").hexdigest() == tile.MODEL_SHA, "wrong model")
        model.seek(64)
        data = model.read(CODES)
        check(len(data) == CODES, "code length")
    run = subprocess.run([exe], input=data, capture_output=True)
    if run.returncode:
        raise ValueError(run.stderr.decode())
    return run.stdout.decode("ascii")


def entropy(counts):
    size = sum(counts)
    return sum(n * math.log2(size / n) for n in counts if n) / size


def align64(n):
    return (n + 63) // 64 * 64


def results(text, ref):
    bins, sizes = [], {}
    selected = None
    for line in text.splitlines():
        if line.startswith("bins "):
            h = list(map(int, line.split()[1:]))
            check(len(h) == 16 and min(h) >= 0 and sum(h) == CODES, "symbol counts")
            bins.append(h)
        elif line.startswith("chosen="):
            check(selected is None and len(sizes) == 2, "choice order")
            selected = line.split("=")[1]
            check(selected == min("AB", key=lambda n: sizes[n, "even"]), "selection rule")
        else:
            d = dict(x.split("=") for x in line.split())
            name, split = d.pop("codec"), d.pop("split")
            n = PANELS if split == "all" else PANELS // 2
            d = {k: int(v) for k, v in d.items()}
            size = d["total"]
            check(d["panels"] == n and d["verified_bytes"] == n * 16384
                  and d["scale_bytes"] == n * 4096 and d["aligned_codes"] % 64 == 0
                  and 0 <= d["raw"] <= n and n*12288 <= d["aligned_codes"] <= n*16384
                  and n*16384 <= d["groups_no_index"] <= n*20480
                  and size == d["aligned_codes"] + n*4096 + 64 + align64(4*(n+1))
                  and (name, split) not in sizes, "byte accounting")
            sizes[name, split] = size
    check(selected and len(bins) == 2 and len(sizes) == 6, "incomplete comparison")
    for name in "AB":
        check(sizes[name, "all"] == sizes[name, "even"] + sizes[name, "odd"] - 64, "metadata")
    print(text, end="")
    hist = [a+b for a,b in zip(*bins)]
    b = entropy(hist)
    print(f"code_bits_H0 even={entropy(bins[0]):.6f} odd={entropy(bins[1]):.6f} all={b:.6f}")
    odd = sizes[selected, "odd"] * 2 / TOTAL
    print(f"selected={selected} held_out_reduction_pct={100*(1-odd):.5f} meets_5pct={int(odd <= .95)}")
    for w, (cpu, gpu) in zip([1, 4], ref):
        print(f"width={w} CPU4_ms={cpu:.5f} GPU_ms={gpu:.5f} "
              f"target_bytes_lt={TOTAL*cpu/gpu:.1f} target_bits_per_weight_lt={5*cpu/gpu:.5f} "
              f"target_reduction_pct_gt={100*(1-cpu/gpu):.5f}")
    for name, amount in [("raw", TOTAL), ("A", sizes["A", "all"]), ("B", sizes["B", "all"]),
                         ("H0_with_FP32", b*CODES/4 + SCALES), ("H0_free_scales", b*CODES/4)]:
        print(f"case={name} B={amount:.1f} saved_pct={100*(1-amount/TOTAL):.5f} "
              "zero_decode_estimate_ms_1,4=" + ",".join(f"{g*amount/TOTAL:.5f}" for c, g in ref)
              + " needed_GB_s_1,4=" + ",".join(f"{amount/c/1e6:.5f}" for c, g in ref))


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("executable", type=Path, nargs="?")
    args = p.parse_args()
    raw = (measure(args.executable.resolve()) if args.executable else
           (HERE / "budget.log").read_text().split("code_bits_H0")[0])
    results(raw, times())

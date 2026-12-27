"""Compare x64 host results with one another and with measured NUC IDs."""
from pathlib import Path
import statistics
from baseline import trials
from compare import matched, read

ROOT = Path(__file__).parent


def cases(filename):
    out = {}
    for line in (ROOT / filename).read_text().splitlines():
        f = line.split()
        if not f:
            continue
        if f[0] == "CASE":
            key = (f[1], f[2], int(f[3]))
            assert key not in out
            tokens, times = [], []
        elif f[0] == "COUNTS":
            assert tokens and len(tokens) == len(times)
            out[key] = (inputs, tokens, times[0] - begin, times[-1] - times[0], int(f[1]), int(f[2]))
        elif f[1] == "INPUT":
            begin = float(f[0])
            inputs = tuple(f[2:])
        elif f[1] == "TOKEN":
            tokens.append(tuple(f[2:6]))
            times.append(float(f[0]))
    return out


if __name__ == "__main__":
    measured = {q: (i, p) for (q, fmt, kernel), i, p, *_ in read(ROOT / "baseline.log", trials())
                if fmt == "QW41" and kernel == "fast"}
    cpu = cases("host-dev.log")
    full = cases("host-full.log")
    assert len(cpu) == 9 and len(full) == 16
    for fmt in ("QW41", "QW4B"):
        n = equal = proposed = accepted = 0
        for i in range(4):
            a = full[fmt, "pi", i]
            b = full[fmt, "pi-twin", i]
            assert a[:2] == b[:2]
            n += len(a[1])
            proposed += b[4]
            accepted += b[5]
            if i:
                assert measured[i][0] == a[0]
                equal += matched(measured[i][1], a[1])[0]
        print(fmt, f"pi_vs_twin_bits={n}/{n} proposed={proposed} accepted={accepted} ID_vs_NUC_fast={equal}/144")
    print("x86-64 development run under Rosetta on macOS")
    for kernel in ("fast", "pi", "pi-twin"):
        firsts, speeds, relative, first_ratio = [], [], [], []
        for i in range(1, 4):
            a = cpu["QW41", kernel, i]
            ref = cpu["QW41", "fast", i]
            assert a[0] == measured[i][0] and len(a[1]) == len(ref[1]) == 48
            if kernel != "fast":
                assert a[:2] == full["QW41", kernel, i][:2]
            firsts.append(a[2])
            speeds.append(47 / a[3])
            relative.append(ref[3] / a[3])
            first_ratio.append(ref[2] / a[2])
            same, bits, prefix = matched(measured[i][1], a[1])
            print(kernel, i, f"first_s={a[2]:.6f} pred_s={speeds[-1]:.4f} id={same} bits={bits} common_prefix={prefix}")
        print(kernel, f"medians first_s={statistics.median(firsts):.5f} pred_s={statistics.median(speeds):.4f}",
              f"first_ratio={statistics.median(first_ratio):.4f} speed_ratio={statistics.median(relative):.4f}")

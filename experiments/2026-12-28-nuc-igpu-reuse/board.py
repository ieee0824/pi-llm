"""Compare independent and fused projections on the same four inputs.

Default is offline log replay. --check opens no socket and reads no key.
--board is one signed RAM launch. It never modifies the boot medium.
"""
import argparse
import hashlib
import re
import struct
from functools import partial
from pathlib import Path
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent.parent
sys.path.insert(0, str(HERE.parent / "2026-12-28-nuc-igpu-speed"))
import measure
from measure import records, vocab, check

EFI = ROOT / "build/nuc/igpu-reuse/esp9/EFI/BOOT/BOOTX64.EFI"
DIGEST = "be08fc3af696e7b0b656309996fbf9007197f285f94d494f2a5548e6819d327f"
STRIPE_EFI = ROOT / "build/nuc/igpu-stripe/esp10/EFI/BOOT/BOOTX64.EFI"
STRIPE_DIGEST = "fede58bc9312f73c7ddc355a5367dfd000a0a6291092510c2521897cb81707d1"
PLAN = [("solo", (pos,)) for pos in range(4)] + [
    (f"batch{n}", tuple(range(n))) for n in (2, 3, 4)]


def cpu_batches(rows, tsc):
    cpu = []
    for i, r in enumerate(records(rows, "BATCH", 4)):
        times = [int(t)/tsc for t in r["cpu4"].split(",")]
        check(int(r["round"]) == i and int(r["verified"]) == 10*vocab.ROWS
              and len(times) == 4 and all(0 < t < 1000 for t in times), "CPU batch results")
        cpu.append(times)
    return cpu


def verify(rows, stripe=False, *, input_bytes=65536):
    slots = 56 if stripe else 52
    _, top, tsc, gpu, wall, first, last = measure.controls(
        rows, slots, 20, 2 if stripe else 1, input_bytes=input_bytes)
    cpu = cpu_batches(rows, tsc)
    head = records(rows, "HEAD", slots)
    obs = []
    index, prev, total = 0, first, 0.
    for i in range(4):
        solo, batch = [None]*4, {}
        plan = PLAN + [("stripe", (i,))] if stripe else PLAN
        for name, positions in (plan if i % 2 == 0 else plan[::-1]):
            # Each column has its own complete score buffer, but all the
            # columns of a walker must name exactly the same time interval.
            interval = None
            for pos in positions:
                r = head[index]
                top(r, pos)
                check(int(r["step"]) == index and r["shader"] == name,
                      "unexpected dispatch order")
                check(int(r["rows"]) == vocab.ROWS and r["crc"] == vocab.CRCS[pos],
                      "incomplete or changed score vector")
                pair = int(r["begin"], 16), int(r["stamp"], 16)
                check(all(0 <= t < 1 << 64 for t in pair), "invalid timestamp")
                check(interval is None or interval == pair, "different stamps in one dispatch")
                interval = pair
                index += 1
            begin, end = interval
            check(index > 1 or begin == first, "wrong initial timestamp")
            gap = ((begin - prev) & 0xffffffff)/gpu
            elapsed = ((end - begin) & 0xffffffff)/gpu
            check(0 <= gap < 5 and 0 < elapsed < 1000, "out of bounds timestamp")
            total += elapsed + gap
            prev = end
            if name == "solo":
                solo[positions[0]] = elapsed
            else:
                batch[len(positions)] = elapsed
        obs.append((cpu[i], solo, batch))
    check(index == len(head) and prev == last and total <= wall*1.04+.1
          and wall-total < max(5., wall*.20), "queue and GPU timestamps disagree")
    return obs, tsc, gpu, wall


def comparison(obs, width):
    # Pair within a round. Do not use a median across different input widths.
    if width == 1:
        # The striped projection uses position i. The CPU width-1 batch
        # always uses position 0, so do not report it as a paired timing.
        samples = [(solo[i], batch[1], None)
                   for i, (_, solo, batch) in enumerate(obs[1:], 1)]
    else:
        samples = [(sum(solo[:width]), batch[width], cpu[width-1])
                   for cpu, solo, batch in obs[1:]]
    old, new, cpu = zip(*samples)
    shorter = all(b < a for a, b in zip(old, new)) and median(new) <= .90*median(old)
    return old, new, cpu, shorter


def report(rows, stripe=False):
    obs, tsc, gpu, wall = verify(rows, stripe)
    measure.clocks(rows)
    print(f"TSC MHz={tsc/1000:.3f} timestamp MHz={gpu/1000:.3f} submission ms={wall:.3f}")

    def values(times):
        return ",".join(f"{t:.4f}" for t in times)

    for i, (cpu, solo, batch) in enumerate(obs):
        print(f"round={i} {'measure' if i else 'warm'} ms cpu4={values(cpu)} "
              f"solo={values(solo)} batch234={values(batch[n] for n in (2,3,4))}"
              + (f" stripe_pos={i} stripe={batch[1]:.4f}" if stripe else ""))

    def spread(t):
        return f"{median(t):.4f}[{min(t):.4f},{max(t):.4f}]"

    if stripe:
        old, new, _, shorter = comparison(obs, 1)
        pairs = ",".join(f"{a/b:.4f}" for a,b in zip(old, new))
        print(f"n=1 ms matched_solo={spread(old)} stripe={spread(new)} "
              f"gpu_speedup={median(old)/median(new):.4f} "
              f"paired_ratios={pairs} shorter={int(shorter)}")
    for n in (2, 3, 4):
        old, new, cpu, shorter = comparison(obs, n)
        pairs = ",".join(f"{a/b:.4f}" for a,b in zip(old, new))
        print(f"n={n} ms solo_sum={spread(old)} batch={spread(new)} cpu4={spread(cpu)} "
              f"ms_per_position={median(new)/n:.4f} gpu_speedup={median(old)/median(new):.4f} "
              f"paired_ratios={pairs} shorter={int(shorter)} "
              f"time_vs_cpu4={median(new)/median(cpu):.4f}")


def check_programs(blob, stripe, *, sweep=False):
    """Match the complete EU arrays in a local EFI, including the optional layout."""
    found = set()
    words = ROOT / "nuc/src/igpu/ring/eu/head"
    for prefix in ("speed", "reuse", "stripe", "sweep"):
        src = (words/f"{prefix}_words.rs").read_text()
        for name, sha, count, data in re.findall(
                r"// (\w+) SHA-256 ([0-9a-f]{64})\n#\[rustfmt::skip\]\n"
                r"pub\(super\) const \1: \[u32; (\d+)\] = \[\n(.*?)\];", src, re.S):
            raw = b"".join(struct.pack("<I", int(x, 16))
                           for x in re.findall(r"0x([a-f0-9]{8}),", data))
            check(len(raw) == 4*int(count) and hashlib.sha256(raw).hexdigest() == sha,
                  f"invalid EU array {name}")
            if raw in blob:
                found.add(name)
    wanted = {"BLOCK16", "BATCH2", "BATCH3", "BATCH4"}
    if stripe:
        wanted.add("STRIPE")
    if sweep:
        check(not stripe, "conflicting schedules")
        wanted = {"SWEEP"}
    check(found == wanted, "unexpected EU programs for this schedule")


def live(args):
    path, digest = (STRIPE_EFI, STRIPE_DIGEST) if args.stripe else (EFI, DIGEST)
    checked_launch(args, path, digest, partial(report, stripe=args.stripe),
                   "stripe" if args.stripe else "reuse", stripe=args.stripe)


def checked_launch(args, path, digest, summary, name, *, stripe=False, sweep=False):
    sys.path.insert(0, str(ROOT / "nuc/lanboot"))
    import serve
    check(serve.NUC == measure.probe.NUC and serve.HOST[0] == measure.probe.HOST[0],
          "expected paired cable")
    check((args.efi is None) == (args.sha256 is None), "provide both --efi and --sha256")
    if args.efi is not None:
        path, digest = args.efi, args.sha256
    blob = serve.application(path, digest)
    check(b"IGPU BATCH round=" in blob, "expected native-reuse")
    check_programs(blob, stripe, sweep=sweep)
    sample = vocab.inputs()
    vocab.expected()
    print(f"checked EFI bytes={len(blob)} sha256={digest} sample={len(sample)} sha256={vocab.SHA}",
          flush=True)
    if args.board:
        # Open the app receiver before the launcher can return. offer()
        # independently verifies the EFI digest again before signing.
        measure.run(args.log, summary, sample=sample, name=name,
                    before_accept=lambda: serve.offer(serve.DEFAULT, path, digest, args.timeout))


def main():
    p = argparse.ArgumentParser(description=__doc__)
    mode = p.add_mutually_exclusive_group()
    mode.add_argument("--check", action="store_true")
    mode.add_argument("--board", action="store_true")
    p.add_argument("log", type=Path, nargs="?")
    p.add_argument("--stripe", action="store_true",
                   help="include one striped single-position comparison per round")
    p.add_argument("--efi", type=Path)
    p.add_argument("--sha256")
    p.add_argument("--timeout", type=int, default=300)
    a = p.parse_args()
    if a.check != (a.log is None):
        p.error("--check takes no log, all other modes require one")
    if a.board or a.check:
        live(a)
    else:
        show = partial(report, stripe=a.stripe)
        show(measure.replay(a.log.read_text(), show))


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError) as e:
        sys.exit(f"Projection check stopped ({e})")

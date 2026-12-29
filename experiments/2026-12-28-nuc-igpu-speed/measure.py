"""Verify the 40 dispatches in one fixed, signed native-speed EFI run."""
import argparse
import contextlib
import io
import os
from pathlib import Path
import socket
import statistics
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2026-12-28-nuc-igpu-uefi"))
import probe
import vocab
from vocab import check

NAMES = ("base64", "base336", "group8", "hot8", "xor8", "wide16",
         "block16", "hot16", "pipe16", "pair32")
DIAGNOSTIC = {"hot8", "hot16", "xor8"}
ORDER = [(i, name) for i in range(4) for name in (NAMES if i % 2 == 0 else NAMES[::-1])]


def records(rows, label, n):
    prefix = "IGPU " + label + " "
    result = []
    for line in rows:
        if not line.startswith(prefix):
            continue
        words = line[len(prefix):].split()
        record = dict(w.split("=", 1) for w in words)
        check(len(record) == len(words), f"duplicate field in {label}")
        result.append(record)
    check(len(result) == n, f"expected {n} {label} records")
    return result


def med(values):
    m = statistics.median(values)
    check(m > 0 and all(abs(v/m-1) <= .04 for v in values), "unstable clock")
    return m


def timing(rows):
    rate, = records(rows, "CLOCK", 1)
    ticks = [int(s) for s in rate["tsc"].split(",")]
    check(len(ticks) == 3 and rate["us"] == "20000", "invalid TSC calibration")
    tsc = med(ticks)/20
    cal = records(rows, "CAL", 3)
    check([c["sample"] for c in cal] == ["0", "1", "2"], "calibration samples")
    check(all(int(c["tsc"]) > 0 and int(c["gpu"]) > 0 for c in cal), "invalid calibration")
    gpu = tsc*med([int(c["gpu"])/int(c["tsc"]) for c in cal])
    check(500000 < tsc < 6000000 and 5000 < gpu < 100000, "invalid clock")
    queue, = records(rows, "QUEUE", 1)
    wall = int(queue["ticks"])/tsc
    return tsc, gpu, wall, int(queue["start"], 16), int(queue["end"], 16)


def controls(rows, slots, cpu_passes, copies=1, *, input_bytes=65536):
    cpu, = records(rows, "CPU", 1)
    lanes = list(map(int, cpu["rows"].split(",")))
    check(int(cpu["restored"]) > 0 and len(lanes) == 4 and min(lanes) > 0 and
          sum(lanes) == cpu_passes*vocab.ROWS and int(cpu["verified"]) == 4*vocab.ROWS,
          "incomplete CPU verification")
    private, guard = records(rows, "PRIVATE", 2)
    chunks = 93*copies + slots//2 + 1
    size = (chunks-1)*2097152 + chunks*4096 + input_bytes
    check(private == dict(chunks=str(chunks), bytes=str(size),
                          weights=str(vocab.WEIGHTS*copies), inputs=str(input_bytes), slots=str(slots)), "DMA layout")
    check(guard == dict(unchanged="1", reserved=str(chunks), until="poweroff"), "changed data")
    check(not any(s.startswith("IGPU MISMATCH ") for s in rows), "score mismatch")
    reference = vocab.expected()

    def top(row, pos):
        a, b, x, y = reference[pos]
        check(int(row["pos"]) == pos and int(row["top"]) == a and
              int(row["second"]) == b and row["bits"] == f"{x:08x},{y:08x}",
              "top two IDs or score bits differ from CPU trace")

    tsc, gpu, wall, first, last = timing(rows)
    obs = []
    for pos, base in enumerate(records(rows, "BASE", 4)):
        top(base, pos)
        obs.append(dict(single=int(base["single"])/tsc, pool4=int(base["pool4"])/tsc))
    check(all(0 < t < 1000 for row in obs for t in row.values()), "invalid CPU duration")
    return obs, top, tsc, gpu, wall, first, last


def verify(rows):
    obs, top, tsc, gpu, wall, first, last = controls(rows, len(ORDER), 4)
    head = records(rows, "HEAD", len(ORDER))
    prev = first
    total = 0
    hot = {}
    for i, (r, (pos, name)) in enumerate(zip(head, ORDER, strict=True)):
        check(int(r["step"]) == i and int(r["pos"]) == pos and r["shader"] == name,
              "unexpected dispatch order")
        check(int(r["rows"]) == vocab.ROWS, "incomplete readback")
        if name not in DIAGNOSTIC:
            top(r, pos)
            check(r["crc"] == vocab.CRCS[pos], "full score CRC")
        elif name.startswith("hot"):
            check(hot.setdefault(pos, r["crc"]) == r["crc"], "repeated-panel CRC")
        begin = int(r["begin"], 16)
        end = int(r["stamp"], 16)
        check(i or begin == first, "wrong initial timestamp")
        gap = ((begin-prev) & 0xffffffff)/gpu
        elapsed = ((end-begin) & 0xffffffff)/gpu
        check(0 <= gap < 5 and 0 < elapsed < 1000, "out of bounds timestamp")
        prev = end
        obs[pos][name] = elapsed
        total += elapsed+gap
    check(prev == last and total <= wall*1.04+.1 and wall-total < max(5., wall*.20),
          "queue and GPU timestamps disagree")
    check(all(0 < t < 1000 for row in obs for t in row.values()), "invalid duration")
    return obs, tsc, gpu, wall


def clocks(rows):
    topo, = records(rows, "TOPO", 1)
    freq, = records(rows, "FREQ", 1)
    engine, = records(rows, "ENGINE", 1)
    n, missing = int(freq["count"]), int(freq["missing"])
    check(n >= 0 and missing >= 0 and n+missing == int(engine["polls"])//256,
          "RPSTAT1 sample count")
    low, high, total = [int(freq[k]) for k in ("low", "high", "sum")]
    if n:
        check(1 <= low <= high <= 511 and low*n <= total <= high*n, "RPSTAT1 statistics")
    else:
        check(low == high == total == 0, "unexpected frequency data")
    print("topology", topo)
    if n:
        f = [int(freq[k])*50/3 for k in ("low", "sum", "high")]
        print(f"GPU active sample MHz min={f[0]:.1f} mean={f[1]/n:.1f} max={f[2]:.1f} "
              f"samples={n} missing={freq['missing']}")
    else:
        print("GPU active frequency unavailable")


def report(rows):
    obs, tsc, gpu, wall = verify(rows)
    clocks(rows)
    elapsed = sum(row[name] for row in obs for name in NAMES)
    print(f"TSC MHz={tsc/1000:.3f} timestamp MHz={gpu/1000:.3f} "
          f"submission ms={wall:.3f} dispatch sum ms={elapsed:.3f}")
    for i, entry in enumerate(obs):
        values = " ".join(f"{k}={entry[k]:.4f}" for k in ("single", "pool4", *NAMES))
        print(f"input {vocab.KEYS[i]} {'measure' if i else 'warm'} ms {values}")

    def values(name):
        return [row[name] for row in obs[1:]]

    for name in ("single", "pool4", *NAMES):
        samples = values(name)
        mid = statistics.median(samples)
        detail = " diagnostic" if name in DIAGNOSTIC else (
            f" weight_GB/s={vocab.WEIGHTS/mid/1e6:.3f}"
            f" vs_base64={statistics.median(values('base64'))/mid:.3f}x"
            f" time_vs_cpu4={mid/statistics.median(values('pool4')):.3f}x")
        print(f"{name:8} min={min(samples):.4f} median={mid:.4f} max={max(samples):.4f} ms{detail}")
    for a, b in (("base64", "base336"), ("base336", "group8"), ("group8", "hot8"),
                 ("group8", "xor8"), ("group8", "wide16"), ("wide16", "block16"),
                 ("block16", "hot16"), ("block16", "pipe16"), ("block16", "pair32")):
        print(f"{a}/{b}", " ".join(f"{r[a]/r[b]:.4f}" for r in obs[1:]))


def replay(text, head_report=report):
    from test_probe import Replay

    class SizeOnly:
        def __len__(self):
            return vocab.SIZE

    data = SizeOnly()
    conn = Replay(text, data)
    log = io.StringIO()
    with contextlib.redirect_stdout(io.StringIO()):
        probe.run(conn, log, "head", sample=data, head_report=head_report)
    check(not conn.read() and text == log.getvalue() and conn.uploaded, "incomplete wire log")
    result = text.split("> IGPU HEAD\n", 1)[1].split("DONE igpu\n", 1)[0]
    return result.splitlines()


@contextlib.contextmanager
def wire_log(path):
    # Reserve a new path before signing, but don't strand an empty file if
    # the launcher never connects. Preserve every partial transcript.
    with path.open("x") as log:
        try:
            yield log
        finally:
            log.flush()
            info = os.fstat(log.fileno())
            if info.st_size == 0:
                with contextlib.suppress(FileNotFoundError):
                    if os.path.samestat(info, path.lstat()):
                        path.unlink()


def run(path, head_report=report, *, sample=None, name="speed", before_accept=None):
    # Same preflight/allow-list/one-shot protocol and byte-identical fixture
    # as the original UEFI-only comparison. No commands from the network.
    if sample is None:
        sample = vocab.inputs()
    with wire_log(path) as log, socket.socket() as server:
        server.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        server.bind(probe.HOST)
        server.listen(1)
        server.settimeout(120)
        if before_accept is not None:
            before_accept()
        print("Listening for the direct NUC", flush=True)
        conn, addr = server.accept()
        with conn:
            check(addr[0] == probe.NUC, "unexpected address")
            probe.run(conn, log, "head", sample=sample, head_report=head_report)
    replay(path.read_text(), head_report)
    print(f"NATIVE_OK {name}", flush=True)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("log", type=Path)
    p.add_argument("--board", action="store_true", help="one live run, default offline replay")
    a = p.parse_args()
    if a.board:
        run(a.log)
    else:
        report(replay(a.log.read_text()))

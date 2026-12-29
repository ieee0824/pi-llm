"""Compare fixed TGL weight paths. One signed boot; subsequent tests reuse RAM."""
import argparse
import hashlib
from pathlib import Path
import re
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-29-nuc-igpu-session"))
import session
from session import check, records, vocab

EFI = session.ROOT / "build/nuc/igpu-weight-stream/esp14/EFI/BOOT/BOOTX64.EFI"
DIGEST = "faa5c575f1bba492bf83b392bfbf07f24fefc7156efbe688e24709c727392a19"
MODES = ("base", "direct", "cache", "llc", "huge", "directhuge", "cachehuge", "llchuge")
LIMITS = {"ratedlow": 64, "ratedone": 112, "ratedtwo": 224}
RATED = ("mid", "rated") + tuple("rated" + s for s in MODES[1:]) + tuple(LIMITS)
AUDIT = HERE.parent / "2026-12-29-nuc-igpu-weight-access/audit.log"


def programs(blob):
    """Compare the *compiled* machine code with independent Intel IGA encodings."""
    check(all(m in blob for m in (b"IGPU STREAM name=", b"IGPU CACHE glob=", b"IGPU RPS cap=",
                                  b"session-cache-changed", b"session-placement")),
          "not a stream image")
    valid = re.findall(r"^IGA 12p1 WEIGHT([1-4]) instructions=\d+ bytes=(\d+) sha256=([a-f0-9]{64})$",
                       AUDIT.read_text(), re.M)
    check([n for n, *_ in valid] == list("1234"), "missing IGA audit")
    # A32 OWord reads r20/r24/r28 of the compiled FD variant. The whole
    # kernel, including dependencies, is checked against the audit.
    first = bytes.fromhex("31900400000024140c50faa900000002")
    offsets = [m.start() for m in re.finditer(re.escape(first), blob)]
    check(len(offsets) == 4, "missing weight-only kernels")
    for n, size, digest in valid:
        check(sum(hashlib.sha256(blob[start:start+int(size)]).hexdigest() == digest
                  for off in offsets for start in range(off, max(0, off-1024), -16)) == 1,
              f"compiled weight kernel {n} differs")


def checked(serve, path, digest):
    blob, sample = session.checked(serve, path, digest)
    programs(blob)
    print("STREAM_IMAGE_OK ff=4 fd=4", flush=True)
    return blob, sample


def triplet(v):
    check(re.fullmatch("[0-9a-f]{8}(,[0-9a-f]{8}){2}", v), "invalid cache registers")
    return [int(x, 16) for x in v.split(",")]


def supported(eligible, c):
    check(set(c) == {"glob", "lncf", "pat"} and re.fullmatch("[0-9a-f]{8}", c["pat"]),
          "invalid cache snapshot")
    _, g2, g5 = triplet(c["glob"])
    _, l2, l5 = triplet(c["lncf"])
    names = ["base", "direct"]
    if c["pat"] == "00000003":
        if g2 == 0x37 and l2 & 0xffff == 0x30:
            names.append("cache")
        if g5 == 0x37 and l5 >> 16 == 0x10:
            names.append("llc")
    if eligible:
        names.extend(["huge"] + [name+"huge" for name in names[1:]])
    return names


def plain(mode):
    if mode in ("mid", "rated") or mode in LIMITS:
        return "base"
    return mode.removeprefix("rated")


def target(mode, rps, guc):
    cap, old, control = (int(rps[k], 16) for k in ("cap", "request", "control"))
    lo, hi = cap >> 16 & 255, cap & 255
    goal = 12 if mode == "mid" else hi
    if (guc == "00000001" and 0 < lo <= goal <= hi <= 25 and
            control != 0xffffffff and
            (not old or 3*lo <= old >> 23 < 3*goal and old == old >> 23 << 23)):
        return f"{(goal*3)<<23:08x}"


class History(session.History):
    limits = dict.fromkeys(MODES + RATED, 336) | LIMITS
    rated_base_modes = ()

    def __init__(self):
        super().__init__()
        self.cache = self.eligible = self.rps = self.guc = None
        self.rates = []

    def available(self):
        choices = supported(self.eligible, self.cache)
        return choices + [name for name in RATED if plain(name) in choices and
                          target(name, self.rps, self.guc)]

    def verify(self, rows, mode):
        stream, = records(rows, "STREAM", 1)
        c, = records(rows, "CACHE", 1)
        rps, = records(rows, "RPS", 1)
        check(set(rps) == {"cap", "info", "request", "control"} and
              all(re.fullmatch("[0-9a-f]{8}", v) for v in rps.values()), "invalid RPS snapshot")
        policy = "base" if mode in self.rated_base_modes else plain(mode)
        if any(row.startswith("IGPU RATE ") for row in rows):
            rate, = records(rows, "RATE", 1)
            guc = rate["guc"]
            check(re.fullmatch("[0-9a-f]{8}", guc), "invalid GuC state")
            level = "stock" if mode in MODES else "mid" if mode == "mid" else "rated"
            goal, restored = "ffffffff", "ffffffff"
            if mode in RATED or mode in self.rated_base_modes:
                goal, restored = target(mode, rps, guc), rps["request"]
                check(goal and self.guc == guc and self.rps and
                      all(self.rps[k] == rps[k] for k in ("cap", "request", "control")),
                      "unverified rate request")
            check(rate == dict(name=level, guc=guc, target=goal, applied=goal, restored=restored),
                  "unverified rate or restore")
        else:
            check(mode in MODES and self.guc is None, "missing rate evidence")
            rate = guc = None
        check(not self.rates or (self.rates[-1] is None) == (rate is None), "changed EFI profile")
        topo, = records(rows, "TOPO", 1)
        n = int(stream["eligible"])
        check(0 <= n <= vocab.WEIGHTS >> 21 and self.eligible in (None, n),
              "inconsistent eligible pages")
        check(policy in supported(n, c) and self.cache in (None, c) and
              c["lncf"].split(",")[0] == topo["l3mocs"], "unavailable cache or page policy")
        promoted = n if policy.endswith("huge") else 0
        idx = 2 if policy.startswith("cache") else 5 if policy.startswith("llc") else 0
        check(stream == dict(name=policy, fd=str(int(policy.startswith("direct"))),
                             index=str(idx), eligible=str(n), large=str(promoted),
                             small=str(vocab.WEIGHTS//4096-512*promoted)), "wrong weight policy")
        super().verify(rows, mode)
        self.cache, self.eligible, self.rps, self.guc = c, n, rps, guc
        self.rates.append(rate)

    def report(self):
        super().report()
        if not self.runs:
            return
        print(f"RPS_readback={self.rps} guc={self.guc}")
        print(f"eligible_2M={self.eligible} cache={self.cache} "
              f"available={','.join(self.available())}")
        # A fresh warm connection alone does not create new CPU observations.
        cpu = [median(col) for col in zip(*(t for t, _, _ in self.runs[0][2][1:]))]
        print("CPU4_reference_ms_1..4", " ".join(f"{t:.4f}" for t in cpu))
        for name in self.limits:
            runs = [r for r in self.runs if r[1] == name]
            if not runs:
                continue
            times = list(zip(*([solo[0], batch[2], batch[3], batch[4]]
                               for r in runs for _, solo, batch in r[2][1:])))
            gpu = [median(t) for t in times]
            print(f"{name} ids={','.join(str(r[0]) for r in runs)} "
                  "GPU_ms_1..4=" + " ".join(f"{x:.4f}" for x in gpu) +
                  " GPU_over_CPU_time=" + " ".join(f"{x/y:.4f}" for x, y in zip(gpu, cpu)) +
                  " weight_GB_s=" + " ".join(f"{vocab.WEIGHTS/x/1e6:.3f}" for x in gpu))


def parse(argv, history_type=History, *, restart=False):
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    if restart:
        p.add_argument("--restart-from", type=int, metavar="COMPLETED_ID",
                       help="require one signed cold reset before --boot")
        p.add_argument("--observed-boot", metavar="CURRENT/FIRST",
                       help="only for differing option numbers after verified unattended USB boot")
    group = p.add_mutually_exclusive_group()
    for flag in ("boot", "attach", "check"):
        group.add_argument("--"+flag, action="store_true")
    p.add_argument("logs", nargs="*", type=Path)
    p.add_argument("--runs", default="", help="comma-separated presets, " + ",".join(history_type.limits))
    p.add_argument("--after", action="append", type=Path, default=[])
    p.add_argument("--finish", action="store_true")
    p.add_argument("--timeout", type=int, default=900)
    p.add_argument("--efi", type=Path)
    p.add_argument("--sha256")
    a = p.parse_args(argv)
    if restart and a.restart_from is not None and (not a.boot or not 0 <= a.restart_from <= session.MAX):
        p.error("--restart-from requires --boot and the number of completed runs")
    if restart and a.observed_boot is not None and (a.restart_from is None or not re.fullmatch(
            r"[0-9a-f]{4}/[0-9a-f]{4}", a.observed_boot)):
        p.error("--observed-boot needs --restart-from and two observed four-digit hex numbers")
    modes = a.runs.split(",") if a.runs else []
    if not 1 <= a.timeout <= 86400 or len(modes) >= session.MAX or any(m not in history_type.limits for m in modes):
        p.error("invalid preset, count or timeout")
    if (a.efi is None) != (a.sha256 is None) or a.efi and not (a.check or a.boot):
        p.error("--efi PATH --sha256 HEX only for --check or --boot")
    a.efi, a.sha256 = a.efi or EFI, a.sha256 or DIGEST
    if a.finish and (not a.attach or modes) or a.after and not a.attach:
        p.error("--finish alone and --after are for --attach")
    if a.boot or a.attach:
        if len(a.logs) != 1:
            p.error("supply one new wire log")
        if a.boot and modes:
            p.error("verify the cold reference before selecting presets")
        if modes:
            if not a.after:
                p.error("supply earlier logs with --after")
            h = session.read_logs(a.after, history_type)
            if not h.runs or h.runs[0][0] != 1 or any(m not in h.available() for m in modes):
                p.error("complete prior evidence with a supported policy is required")
    elif a.check == bool(a.logs) or modes:
        p.error("use --check or provide logs for offline replay")
    return a, modes


def main(argv):
    a, modes = parse(argv)
    if a.check or a.boot or a.attach:
        history = session.live(a, modes, history_type=History, check_image=checked, quiet=True)
    else:
        history = session.read_logs(a.logs, History)
    if history is not None:
        history.report()


if __name__ == "__main__":
    try:
        main(sys.argv[1:])
    except (OSError, ValueError, KeyError) as error:
        sys.exit(f"Stream stopped ({error})")

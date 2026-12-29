"""One signed boot, one upload, and bounded resident QW41 measurements.

Use --boot LOG to start, --attach LOG to resume, or LOG [LOG ...] to
validate wire transcripts offline. Detaches by default. No boot variable,
disk write, firmware update or arbitrary command is part of this protocol.
"""
import argparse
import contextlib
import io
from pathlib import Path
import re
from statistics import median
import sys
import time

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent.parent
sys.path.insert(0, str(HERE.parent / "2026-12-28-nuc-igpu-reuse"))
import board
from board import measure, records, vocab, check
from measure import probe

EFI = ROOT / "build/nuc/igpu-session/esp13/EFI/BOOT/BOOTX64.EFI"
DIGEST = "459146709b9504d7268b3c99f322a2eb7e52ae5c90385231079eb6b78143b6a6"
LIMITS = {"base": 336, "low": 64, "one": 112, "two": 224}
MAX = 24
SCORES = 52 * vocab.ROWS


class History:
    """A replay across connections checks the entire chain, including detach."""
    limits = LIMITS
    input_bytes = 65536

    def __init__(self):
        self.last = None
        self.csb = None
        self.context = None
        self.cpu = None
        self.intervals = set()
        self.runs = []
        self.finished = False

    def resume(self, i, cold, extra):
        check(not self.finished and 0 <= i <= MAX and (i == 0) == cold,
              "expected different boot state")
        check(self.last is None or self.last == i, "missing or repeated connection")
        check(i + int(cold) + extra <= MAX, "too many requests")
        self.last = i
        if i == 0:
            self.csb = 0x7007

    def verify(self, rows, mode):
        i = self.last + 1
        s, = records(rows, "SESSION", 1)
        hi = s.pop("els_hi", "")
        check(hi in ("00000000", f"{i << 5:08x}") and s == dict(
            id=str(i), limit=str(self.limits[mode]), reused=str(int(i > 1)), max=str(MAX)),
            "wrong session or thread limit")
        engine, = records(rows, "ENGINE", 1)
        trace, = records(rows, "TRACE", 1)
        csb = int(engine["csb"], 16)
        check(engine["status"] == "00018001" and engine["mi"] == "00000200"
              and engine["head"] == engine["tail"] == "00003200"
              and trace["fault"] == "00000000" and trace["start"] == "007c8000"
              and trace["ctl"] == "00003000" and not int(trace["ccid"], 16) & 1
              and 0 <= csb < 0xffffffff and csb != self.csb, "invalid completion state")
        prior = records(rows, "PRIOR", 2 if i > 1 else 0)
        # A new TCP attachment can start mid-chain. The firmware still has
        # the original receipt. Joined replay checks it on the host too.
        for p in prior:
            check(set(p) == set("tail head start ctl hws mi status high mode csb head2 ccid".split())
                  and all(re.fullmatch("[0-9a-f]{8}", v) for v in p.values()), "invalid idle sample")
            live = tuple(int(p[k], 16) for k in ("tail", "head", "start", "ctl", "high"))
            kept = live[:4] == (0x3200, 0x3200, 0x7c8000, 0x3000)
            old_hi = (0, (i-1) << 5) if self.context is None else (self.context[0],)
            ccid = int(p["ccid"], 16)
            check((not any(live) or (kept and live[4] in old_hi))
                  and not ccid & 1 and (self.context is None or ccid == self.context[1]
                                        or (not any(live) and ccid == 0))
                  and p["head2"] == p["head"] and p["mode"] == p["hws"] == "00000000"
                  and p["mi"] == "00000200" and p["status"] == "00018001"
                  and int(p["csb"], 16) not in (csb, 0xffffffff)
                  and p["csb"] == prior[0]["csb"]
                  and (self.csb is None or int(p["csb"], 16) == self.csb), "invalid prior state")
        cpu = tuple(row for row in rows if row.startswith(
            ("IGPU CLOCK ", "IGPU CPU ", "IGPU BATCH ", "IGPU BASE ")))
        check(self.cpu is None or cpu == self.cpu, "changed cached CPU reference")
        q, = records(rows, "QUEUE", 1)
        pair = (int(q["start"], 16), int(q["end"], 16))
        check(pair not in self.intervals, "replayed GPU interval")
        obs, _, _, wall = board.verify(rows, input_bytes=self.input_bytes)
        with contextlib.redirect_stdout(io.StringIO()):
            measure.clocks(rows)
        freq, = records(rows, "FREQ", 1)
        self.intervals.add(pair)
        self.cpu, self.last, self.csb = cpu, i, csb
        self.context = (int(hi, 16), int(trace["ccid"], 16))
        self.runs.append((i, mode, obs, wall, freq, csb))

    def report(self):
        def spread(times):
            return f"{median(times):.4f}[{min(times):.4f},{max(times):.4f}]"

        for i, name, obs, wall, freq, csb in self.runs:
            values = [[solo[0], batch[2], batch[3], batch[4]]
                      for _, solo, batch in obs[1:]]
            print(f"id={i} mode={name} limit={self.limits[name]} reused={int(i > 1)} "
                  f"csb={csb:08x} scores={SCORES} wall_ms={wall:.4f} "
                  f"rpstat1={freq['low']}..{freq['high']} n={freq['count']} "
                  f"missing={freq['missing']} GPU_ms_1..4=" +
                  " ".join(spread(t) for t in zip(*values)))
        print(f"SESSION_OK last={self.last} measured={len(self.runs)} "
              f"scores={len(self.runs)*SCORES} closed={int(self.finished)}")


class Session:
    def __init__(self, history, cold, modes, finish):
        check(all(m in history.limits for m in modes), "unknown preset")
        self.history, self.cold = history, cold
        self.modes, self.finish = modes, finish

    def first(self, rows):
        check(self.cold and self.history.last == 0, "unexpected initial submission")
        self.history.verify(rows, "base")

    def open(self, send, line, simple, gather):
        send("IGPU SESSION")
        reply = re.fullmatch(r"SESSION id=(0|[1-9][0-9]?) max=24 ready=([01])", line())
        check(reply and int(reply[2]) == int(not self.cold), "session unavailable")
        self.history.resume(int(reply[1]), self.cold, len(self.modes))
        if self.cold:
            return False
        self.more(send, line, simple, gather)
        return True

    def more(self, send, line, simple, gather):
        def status():
            simple("IGPU SESSION", f"SESSION id={self.history.last} max={MAX} ready=1")

        if self.cold:
            status()
        for mode in self.modes:
            i = self.history.last + 1
            rows = gather(f"NEXT {i} {mode}")
            if not rows or rows[-1] != "IGPU OK head":
                # Do not retry a request whose execution is uncertain. A
                # failed GPU run parks the device until power-off.
                if rows and rows[-1].startswith("IGPU STOP "):
                    simple("PING", "PONG")
                    send("IGPU SESSION")
                    state = line()
                    if state == f"SESSION id={i-1} max={MAX} ready=0":
                        simple("QUIT", "BYE")
                raise ValueError(f"stopped at {i} {rows[-1:]}")
            probe.check_map(rows, True, "screen", 3+i, head=True,
                            head_report=lambda r: self.history.verify(r, mode),
                            previous_csb=self.history.csb)
            status()
        simple("PING", "PONG")
        if self.finish:
            simple("QUIT", "BYE")
            self.history.finished = True
        else:
            simple("IGPU DETACH", "DETACHED")


def run(conn, log, sample, session):
    probe.run(conn, log, "head", sample=sample, head_report=session.first, session=session)


def replay(text, history=None):
    from test_probe import Replay

    class SizeOnly:
        def __len__(self):
            return vocab.SIZE

    cold = "> IGPU HEAD\n" in text
    sample = SizeOnly() if cold else None
    modes = re.findall(r"^> IGPU NEXT [0-9]+ ([a-z][a-z0-9]*)$", text, re.M)
    conn = Replay(text, sample)
    log = io.StringIO()
    if history is None:
        history = History()
    with contextlib.redirect_stdout(io.StringIO()):
        run(conn, log, sample, Session(history, cold, modes, text.endswith("> QUIT\nBYE\n")))
    check(not conn.read() and log.getvalue() == text and conn.uploaded == cold, "incomplete wire log")
    return history


def read_logs(paths, history_type=History):
    history = history_type()
    for path in paths:
        # read_bytes keeps CRLF and trailing framing errors detectable.
        replay(path.read_bytes().decode("ascii"), history)
    return history


def checked(serve, path, digest):
    blob = serve.application(path, digest)
    check(b"IGPU SESSION id=" in blob and b"IGPU PRIOR tail=" in blob and b"session-guard" in blob
          and b"ERROR session-not-ready" in blob,
          "expected native-session")
    board.check_programs(blob, False)
    sample = vocab.inputs()
    vocab.expected()
    print(f"checked EFI bytes={len(blob)} sha256={digest} sample={len(sample)} sha256={vocab.SHA}",
          flush=True)
    return blob, sample


def boot(serve, app, blob, timeout, *, restart_from=None, observed_boot=None):
    # Only a launcher that returned *before* an application connected can
    # receive a second, identical signed image. No repeat of the HEAD upload.
    key = serve.signer(serve.DEFAULT)
    with serve.listener(serve.HOST) as launch:
        begin = None
        if restart_from is not None:
            # Both listeners and the next validated EFI must already be
            # available. Never repeat a cold reset after a timeout.
            import restart
            restart.on_listener(app, restart_from, key, timeout, observed_boot)
            begin = time.monotonic()
        serve.start_ram(launch, app, key, blob, timeout, since=begin)


def live(a, modes, *, quiet=False, history_type=History, check_image=None):
    sys.path.insert(0, str(ROOT / "nuc/lanboot"))
    import serve
    check(serve.NUC == probe.NUC and serve.HOST[0] == probe.HOST[0], "wrong cable")
    sample = None
    if not a.attach:
        blob, sample = (check_image or checked)(serve, a.efi or EFI, a.sha256 if a.efi else DIGEST)
        if a.check:
            return
    log, = a.logs
    history = read_logs(a.after, history_type)
    if a.after:
        check(not history.finished and history.last + len(modes) <= MAX,
              "the previous session is closed or has too few runs left")
    session = Session(history, a.boot, modes, a.finish)
    with measure.wire_log(log) as f, serve.listener(probe.HOST) as app:
        if a.boot:
            boot(serve, app, blob, a.timeout, restart_from=getattr(a, "restart_from", None),
                 observed_boot=getattr(a, "observed_boot", None))
        if not quiet:
            print("Waiting for the direct NUC application", flush=True)
        app.settimeout(150 if a.boot else a.timeout)
        conn, addr = app.accept()
        with conn:
            check(addr[0] == probe.NUC, "unexpected peer")
            # The full wire transcript is always flushed to the new log.
            with contextlib.redirect_stdout(io.StringIO()) if quiet else contextlib.nullcontext():
                run(conn, f, sample, session)
    return read_logs([*a.after, log], history_type)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    action = p.add_mutually_exclusive_group()
    for flag in ("check", "boot", "attach"):
        action.add_argument("--"+flag, action="store_true")
    p.add_argument("logs", nargs="*", type=Path)
    p.add_argument("--runs", default="", help="ordered extra presets from base,low,one,two")
    p.add_argument("--after", action="append", type=Path, default=[],
                   help="on attach, verify the prior log(s) in order and require the same counter")
    p.add_argument("--finish", action="store_true", help="end the lab instead of detaching")
    p.add_argument("--efi", type=Path)
    p.add_argument("--sha256")
    p.add_argument("--timeout", type=int, default=300)
    a = p.parse_args()
    modes = a.runs.split(",") if a.runs else []
    if a.check and a.logs or (a.boot or a.attach) and len(a.logs) != 1:
        p.error("--check uses no log and --boot or --attach require one new log")
    if (a.efi is None) != (a.sha256 is None) or a.efi and not (a.boot or a.check):
        p.error("--efi and --sha256 are paired and only used by --boot or --check")
    if not 1 <= a.timeout <= 86400 or len(modes) >= MAX or any(m not in LIMITS for m in modes):
        p.error("invalid timeout, preset or run count")
    if (a.finish or modes) and not (a.boot or a.attach):
        p.error("--finish and --runs are for live measurements only")
    if a.after and not a.attach:
        p.error("--after requires --attach")
    if a.check or a.boot or a.attach:
        history = live(a, modes)
        if history is not None:
            history.report()
    else:
        if not a.logs:
            p.error("specify one or more wire logs for replay")
        read_logs(a.logs).report()


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, KeyError) as e:
        sys.exit(f"Session stopped ({e})")

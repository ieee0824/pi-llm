"""Check that a completed ID is rejected, then close TCP without DETACH.

One diagnostic for a verified resident session after a long idle interval.
Never offers an EFI or weights. Requires the preceding successful log(s).
"""
import argparse
import contextlib
import io
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from session import MAX, ROOT, check, measure, probe, read_logs, run


class Duplicate:
    def __init__(self, history):
        check(history.runs and not history.finished, "no open lab to verify")
        self.i, self.preset = history.runs[-1][:2]
        check(0 < self.i < MAX, "expected an active lab with remaining space")

    def first(self, rows):
        raise ValueError("unexpected initial measurement")

    def open(self, send, line, simple, gather):
        state = f"SESSION id={self.i} max={MAX} ready=1"
        simple("IGPU SESSION", state)
        check(gather(f"NEXT {self.i} {self.preset}") == ["IGPU STOP session-order"],
              "duplicate request was not rejected")
        simple("IGPU SESSION", state)
        simple("PING", "PONG")
        # Stop reading and drop the connection, as if the Mac client exited.
        # A separate --attach invocation must still resume at this ID.
        return True


def replay_duplicate(text, history):
    from test_probe import Replay
    conn, log = Replay(text, None), io.StringIO()
    with contextlib.redirect_stdout(io.StringIO()):
        run(conn, log, None, Duplicate(history))
    check(not conn.read() and log.getvalue() == text and not conn.uploaded, "bad disconnect record")


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--after", type=Path, action="append", required=True)
    p.add_argument("--attach", action="store_true", help="otherwise only replay")
    p.add_argument("log", type=Path)
    a = p.parse_args()
    h = read_logs(a.after)
    if a.attach:
        sys.path.insert(0, str(ROOT / "nuc/lanboot"))
        import serve
        test = Duplicate(h)
        with measure.wire_log(a.log) as f, serve.listener(probe.HOST) as app:
            print("Waiting for the resident lab", flush=True)
            app.settimeout(120)
            conn, addr = app.accept()
            with conn:
                check(addr[0] == probe.NUC, "unexpected peer")
                run(conn, f, None, test)
    replay_duplicate(a.log.read_bytes().decode("ascii"), h)
    print(f"STALE_REJECTED id={h.last} uploads=0 measured=0 detach=0")


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, KeyError) as e:
        sys.exit(f"Resume test stopped ({e})")

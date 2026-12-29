"""Replay the complete 15a/15b baseline and the refused 15c attempt offline."""
import contextlib
import io
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
import stream
from stream import session, check, records, HERE
from test_probe import Replay


def verify(text, history):
    conn = Replay(text, None)
    log = io.StringIO()
    check(history.last == len(history.runs) == 8 and not history.finished,
          "need the first eight measured dispatch sets")
    with contextlib.redirect_stdout(io.StringIO()):
        try:
            session.run(conn, log, None, session.Session(history, False, ["mid"], False))
        except ValueError as error:
            check(str(error) == "stopped at 9 ['IGPU STOP session-rate-changed']", "different failure")
        else:
            raise ValueError("expected preflight stop")
    check(not conn.uploaded and not conn.read() and log.getvalue() == text and history.last == 8,
          "incomplete refusal log")
    rows = text.splitlines()
    check(text.endswith("IGPU STOP session-rate-changed\nDONE igpu\n> PING\nPONG\n"
                        "> IGPU SESSION\nSESSION id=8 max=24 ready=0\n> QUIT\nBYE\n"),
          "unexpected session state or no BYE")
    m, = records(rows, "MAP", 1)
    rate, = records(rows, "RATE", 1)
    check(m == dict.fromkeys(("bound", "detached", "pinned", "submitted", "drained"), "0"),
          "unexpected mapping or submission")
    check(rate == dict(name="mid", guc="00000001", target="ffffffff",
                       applied="ffffffff", restored="ffffffff"), "unexpected request")
    check(not any(row.startswith(("IGPU HEAD ", "IGPU QUEUE ", "IGPU ENGINE ", "IGPU SESSION ",
                                  "IGPU RESERVED ", "IGPU FREQ ")) for row in rows),
          "unexpected measurement")
    ack = records(rows, "ACK", 2)
    check(all(r["after_gt"] == r["after_render"] == "00000000" for r in ack), "wake state")


if __name__ == "__main__":
    history = session.read_logs([HERE/"board-15a.log", HERE/"board-15b.log"], stream.History)
    verify((HERE/"board-15c.log").read_bytes().decode("ascii"), history)
    print("STOP_OK complete=8 refused=9 submitted=0 request=none wake_released=1 BYE=1")

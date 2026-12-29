"""Recover only the complete first run of the original failed transition."""
import contextlib
import io
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from session import History, Session, check, run, vocab
from test_probe import Replay


def check_stop(text):
    class SizeOnly:
        def __len__(self):
            return vocab.SIZE

    sample = SizeOnly()
    conn = Replay(text, sample)
    log, h = io.StringIO(), History()
    with contextlib.redirect_stdout(io.StringIO()):
        try:
            run(conn, log, sample, Session(h, True, ["low"], False))
        except ValueError as e:
            check(str(e) == "stopped at 2 ['IGPU STOP session-state-changed']", "different error")
        else:
            raise ValueError("expected a refusal before second submission")
    check(conn.uploaded and not conn.read() and text == log.getvalue() and h.last == 1
          and len(h.runs) == 1 and text.count("> IGPU NEXT ") == 1, "incomplete refusal log")
    tail = text.split("> IGPU NEXT 2 low\n")[1]
    check(tail.endswith("IGPU STOPSTATE tail=00000000 head=00000000 start=00000000 "
                        "ctl=00000000 hws=00000000 mi=00000200 status=00018001 "
                        "high=00000000 mode=00000000 csb=00001001 head2=00000000\n"
                        "IGPU STOP session-state-changed\nDONE igpu\n> PING\nPONG\n"
                        "> IGPU SESSION\nSESSION id=1 max=24 ready=0\n> QUIT\nBYE\n"),
          "unexpected idle or termination")
    check(not any(row.startswith(("IGPU MAP ", "IGPU IMAGE ", "IGPU HEAD ", "IGPU QUEUE ",
                                  "IGPU ENGINE ", "IGPU SESSION ", "IGPU RESERVED "))
                  for row in tail.splitlines()), "possible second execution")
    return h


if __name__ == "__main__":
    history = check_stop(Path(__file__).with_name("board-12a-stop.log").read_text())
    print("SESSION_STOP id=2 submitted=0 reason=session-state-changed")
    with contextlib.redirect_stdout(io.StringIO()) as info:
        history.report()
    print(info.getvalue().splitlines()[0])

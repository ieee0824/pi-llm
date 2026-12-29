"""Replay the complete long disconnect from the recorded Mac and GPU evidence."""
import csv
from datetime import datetime, timedelta
import hashlib
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
import check_resume
import compare
from session import HERE, MAX, SCORES, check, measure, replay

FILES = ["board-13b.log", "resume-13.log", "board-13c.log", "status-13.log"]


def verify(root=HERE):
    with (root/"standby-times.tsv").open() as f:
        rows = list(csv.DictReader(f, delimiter="\t"))
    check([r["wire_log"] for r in rows] == FILES, "expected four successive connections")
    data, times = [], []
    for r in rows:
        blob = (root/r["wire_log"]).read_bytes()
        check(hashlib.sha256(blob).hexdigest() == r["sha256"], "different wire log")
        data.append(blob.decode("ascii"))
        times.extend(datetime.fromisoformat(r[k]) for k in ("created_utc", "last_write_utc"))
    check(all(t.utcoffset() == timedelta(0) for t in times) and times == sorted(times), "Mac times")
    delay = (times[2] - times[1]).total_seconds()
    check(delay > 31*60, "insufficient time without listener")
    b, duplicate, c, status = data
    h = compare.pair((root/"board-13a.log").read_bytes().decode("ascii"), b)
    check(h.last == 10 and [r[1] for r in h.runs] == compare.PLAN, "initial plan")
    check_resume.replay_duplicate(duplicate, h)
    replay(c, h)
    check(h.last == 11 and h.runs[-1][1] == "base", "expected one fresh 336 run")
    replay(status, h)
    check(h.last == 11 and len(h.runs) == len(h.intervals) == 11 and not h.finished
          and not any("SEND " in s for s in data), "extra transfer or submission")
    # Secondary plausibility check only. Unlike the Mac time, this includes
    # the duplicate request, another connection and the whole 11th submission.
    (_, clock10, _, _, end10), (_, clock11, _, _, end11) = [
        measure.timing(s.rsplit("> IGPU NEXT ", 1)[1].splitlines()) for s in (b, c)]
    gpu_seconds = (end11 - end10) / (500 * (clock10 + clock11))
    print(f"listener_off_s={delay:.3f} stale_reply_s={(times[3]-times[1]).total_seconds():.3f} "
          f"Mac_log_end10_to_end11_s={(times[5]-times[1]).total_seconds():.3f} "
          f"GPU_end10_to_end11_s_approx={gpu_seconds:.3f}")
    print(f"duplicate_id=10 rejected=1 detach=0 new_id=11 status_only_id={h.last} "
          f"uploads=1 scores={SCORES*len(h.runs)} remaining={MAX-h.last}")
    return h


if __name__ == "__main__":
    verify()

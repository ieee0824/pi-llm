"""Validate the two independent hardware sessions around the single signed reset."""
import contextlib
import io
from pathlib import Path
import re
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/"2026-12-29-nuc-igpu-panel-share"))
from board_share import History, check, session

SMALL = "IGPU GOP width=800 height=600 base=4000000000 bytes=1920000"
FULL = "IGPU GOP width=1920 height=1080 base=4000000000 bytes=8294400"
MODE = "IGPU MODE from=800x600 to=1920x1080"
STATE = "RESTART id=1 idle=1 current=0005 first=0004 next=none"


def lines(path):
    text = path.read_bytes().decode("ascii")
    check(text.endswith("\n") and "\r" not in text, "invalid framing")
    return text.splitlines()


def verify_session(path, summary):
    h = session.read_logs([path], History)
    check(h.last == 1 and len(h.runs) == 1 and not h.finished, "expected one fresh sample")
    with contextlib.redirect_stdout(io.StringIO()) as report:
        h.report()
    check(report.getvalue().splitlines() == summary, "summary differs from wire transcript")
    rows = lines(path)
    check([s for s in rows if s.startswith(("IGPU GOP ", "IGPU MODE "))] ==
          [SMALL, SMALL, MODE] + [FULL]*5, "GOP mode change or readback")
    check(rows.index("> IGPU SCAN") < rows.index(MODE) < rows.index(FULL) <
          rows.index("> IGPU STRIP"), "unexpected mode selection point")
    check(rows.count("SEND head 194510848") == 1 and
          rows.count("IGPU DISPLAY words=98304 restored=1") == 4, "transfer or restore count")
    check(any(s.startswith("IGPU RATE name=stock ") for s in rows), "not the baseline")
    return [s.partition(" begin=")[0] for s in rows if s.startswith("IGPU HEAD step=")]


def compare(directory):
    pre = lines(directory/"preflight22.log")
    load = lines(directory/"load22.log")
    signed = lines(directory/"signed22.log")
    check(load[:3] == signed[:3] == pre, "different images or inputs")
    proof = re.fullmatch(r"checked EFI bytes=(\d+) sha256=([a-f0-9]{64}) sample=194510848 "
                         r"sha256=([a-f0-9]{64})", pre[0])
    check(proof and pre[1:] == ["STREAM_IMAGE_OK ff=4 fd=4","SHARE_IMAGE_OK kernels=28"],
          "invalid preflight")
    check(lines(directory/"status22-before.log") == lines(directory/"status22-after.log")
          == [STATE], "different boot state")
    wait = "Waiting for the paired NUC launcher"
    verified = f"Verified in NUC RAM bytes={proof[1]} sha256={proof[2]}"
    check(load[3:5] == [wait,verified], "initial load")
    check(signed[3:6] == [STATE,"RESTARTING cold id=1",wait], "reset sequence")
    connect = re.fullmatch(r"Next launcher connected after (\d+\.\d+) s",signed[6])
    done = re.fullmatch(r"Next EFI verified after (\d+\.\d+) s",signed[8])
    check(connect and done and 0 < float(connect[1]) < float(done[1]) and signed[7]==verified,
          "missing launcher connection or hash")
    check(signed[9:11] == ["Launcher returned before application. Offering same EFI once.",verified],
          "unexpected retry path")
    before = verify_session(directory/"board-22a.log",load[5:])
    after = verify_session(directory/"board-22b.log",signed[11:])
    check(before==after and len(before)==52, "score checksums, top results or schedule differ")
    print(f"resets=1 launcher_s={connect[1]} first_verified_s={done[1]} extra_efi_offers=1")
    print(f"states=0->1,0->1 uploads=1,1 matching_slots={len(before)} scores_each={session.SCORES}")
    print("GOP=800x600->1920x1080 twice pixel_restores=8 idle=1")
    print("RESET_BOARD_OK")


def continued(directory):
    h = session.read_logs([directory/"board-22b.log", directory/"board-22c.log"], History)
    check(h.last==12 and not h.finished and len(h.runs)==12, "expected one forward pass")
    with contextlib.redirect_stdout(io.StringIO()) as report:
        h.report()
    check(lines(directory/"time22.log")==report.getvalue().splitlines(), "timing report")
    check(lines(directory/"status22-ready.log")==[STATE.replace("id=1 ","id=12 ")],"final state")
    check(all(f["low"]==f["high"]=="66" and f["missing"]=="0"
              for *_,f,_csb in h.runs[1:]), "unexpected GPU frequency")
    samples = sum(int(row[4]["count"]) for row in h.runs[1:])
    print(f"rated_samples_at_1100MHz={samples} scores_after_reboot={12*session.SCORES} idle=1 remaining=12")
    print("RESUME_BOARD_OK")


if __name__ == "__main__":
    compare(HERE)
    continued(HERE)

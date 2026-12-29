"""One manually selected experiment on the direct RAM NUC. No resets or disk writes on the board."""
from contextlib import contextmanager
from hashlib import file_digest
from pathlib import Path
from time import monotonic
import argparse
import re
import socket
import struct
import sys

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
sys.path.insert(0, str(HERE.parent/"2026-12-28-nuc-igpu-uefi"))
import tile
import vocab

SIZE = 1_929_527_360
MODEL = f"QW41 {SIZE} 1ef377ed"
KERNEL = "pi-block-guide-avx2-pool4"
PROFILE = ("PORT zswap", "ATTENTION soft", "SWIGLU wide", "DRAFT 3 40 dep-80-70-70")
FIXED = ("be348dd9", "67884b30", "639b3169", "c52b0bab")
DIRECT = ("10.0.2.100", 24041)
PEER = "10.0.2.15"
FRESH = "SESSION id=0 max=24 ready=0"
RESIDENT = "SESSION id=1 max=24 ready=1"


def require(ok, reason):
    if not ok:
        raise ValueError(reason)


def pinned(f, sha):
    require(file_digest(f, "sha256").hexdigest() == sha, "unexpected input file")
    f.seek(0)


def activation():
    with tile.HIDDEN.open("rb") as source:
        pinned(source, tile.HIDDEN_SHA)
        found = {}
        for record in iter(lambda: source.read(8200), b""):
            require(len(record) == 8200, "truncated activation")
            key = struct.unpack_from("<II", record)
            if key in vocab.KEYS:
                require(key not in found, "duplicate activation")
                found[key] = record[8:]
    return b"".join(found[k] for k in vocab.KEYS)


class Board:
    def __init__(self, conn, stream, log):
        self.conn, self.f, self.log = conn, stream, log
        self.live = False

    def read(self):
        raw = self.f.readline(65537)
        require(len(raw) <= 65536 and raw.endswith(b"\n"), "no complete response")
        row = raw[:-1].decode("ascii")
        require(all(" " <= ch <= "~" for ch in row), "unexpected non-printable response")
        print(row, file=self.log, flush=True)
        if row.startswith(("ERROR", "IGPU STOP")):
            raise ValueError(row)
        return row

    def send(self, request):
        require("\n" not in request and "\r" not in request, "bad line")
        print(">", request, file=self.log, flush=True)
        self.conn.sendall((request+"\n").encode("ascii"))

    def ask(self, request, expected=None):
        self.send(request)
        row = self.read()
        require(expected is None or row == expected, (request, row, expected))
        return row

    def config(self):
        self.ask("STATUS", f"MODEL {MODEL} {KERNEL}")
        self.ask("REUSE", "REUSE 1")
        for request in PROFILE:
            self.ask(request, request)

    def load(self, model):
        state = self.ask("STATUS")
        if state == "MODEL none scalar":
            begin = monotonic()
            self.ask(f"LOAD {SIZE} 1ef377ed", f"SEND {SIZE} 1ef377ed")
            sent = 0
            while sent < SIZE:
                block = model.read(min(4 << 20, SIZE-sent))
                require(block, "truncated model")
                self.conn.sendall(block)
                sent += len(block)
                require(self.read() == f"RECEIVED {sent}", "wrong chunk acknowledgement")
                if sent % (256 << 20) == 0 or sent == SIZE:
                    print("RAM", sent, "bytes", round(monotonic()-begin, 2), "s", flush=True)
            require(self.read() == "LOADED "+MODEL, "model verification")
        else:
            require(state.startswith("MODEL "+MODEL+" "), "occupied model slot")
        self.ask("KERNEL "+KERNEL, "KERNEL "+KERNEL)
        self.config()

    def control(self, action, hidden=None):
        self.send("IGPU "+action)
        if hidden is not None:
            require(len(hidden) == 32768 and self.read() == "SEND four 32768",
                    "not the four-column generation image")
            self.conn.sendall(hidden)
        rows = []
        for _ in range(120):
            row = self.read()
            if row == "DONE igpu":
                break
            rows.append(row)
        else:
            raise ValueError("unterminated report")
        require(rows and rows[-1] == "IGPU OK "+action.lower(), (action, rows[-1:]))
        if action in ("STRIP", "HEAD"):
            launched = int(action == "HEAD")
            require("IGPU DISPLAY words=98304 restored=1" in rows and
                    f"IGPU MAP bound=96 detached=96 pinned=0 submitted={launched} drained={launched}" in rows,
                    "mapping or display not restored")
        if hidden is not None:
            check_head(rows)
        print("completed", action, flush=True)


def check_head(rows):
    scores = [r for r in rows if r.startswith("IGPU HEAD step=")]
    for index, (score, crc) in enumerate(zip(scores, FIXED, strict=True)):
        require(score.startswith(f"IGPU HEAD step={index} pos={index} shader=batch4 rows=151936 crc={crc} "),
                score)
    require(len(set(r.split(" begin=")[1] for r in scores)) == 1, "expected a single dispatch")
    for prefix in ("IGPU SHARE name=ratedouterx panels=4,1,1,4", "IGPU PRIVATE unchanged=1 reserved=96 ",
                   "IGPU SESSION id=1 limit=336 reused=0 max=24 ", "IGPU RATE name=stock "):
        require(sum(r.startswith(prefix) for r in rows) == 1, ("missing", prefix))


@contextmanager
def connect(log):
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as server:
        server.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        server.bind(DIRECT)
        server.listen(1)
        server.settimeout(120)
        conn, addr = server.accept()
        with conn, conn.makefile("rb") as stream:
            require(addr[0] == PEER and conn.getsockname() == DIRECT, "unexpected endpoints")
            conn.settimeout(180)
            conn.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
            b = Board(conn, stream, log)
            require(b.read() == "READY pillm-nuc/1", "unexpected application")
            b.ask("PING", "PONG")
            b.ask("CAPS", "RAM 1")
            receipt = b.ask("IGPU SESSION")
            require(receipt in (FRESH, RESIDENT), "unknown session")
            b.live = receipt == RESIDENT
            yield b
            b.ask("IGPU DETACH" if b.live else "DETACH", "DETACHED")


def setup(log, *, load_only=False):
    hidden = activation()
    with tile.MODEL.open("rb") as model:
        pinned(model, tile.MODEL_SHA)
        require(tile.MODEL.stat().st_size == SIZE, "model size")
        begin = monotonic()
        with connect(log) as b:
            require(not b.live, "already prepared")
            b.load(model)
            require(b.ask("VSTATE").startswith("VSTATE 1 0 1 "), "unexpected CPU profile")
            if not load_only:
                for cmd in ("PROBE", "SCAN", "STRIP", "STRIP", "STRIP"):
                    b.control(cmd)
                b.control("HEAD", hidden)
                b.ask("IGPU SESSION", RESIDENT)
                b.live = True
                b.ask("FOUR CPU", "FOUR cpu serial=1")
            print("setup_s", round(monotonic()-begin, 4), flush=True)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--live", action="store_true", required=True)
    p.add_argument("--load-only", action="store_true")
    p.add_argument("log", type=Path)
    a = p.parse_args()
    with a.log.open("x", encoding="ascii") as log:
        setup(log, load_only=a.load_only)

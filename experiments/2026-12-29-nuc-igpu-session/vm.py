"""Cold command checks on an unsupported GPU. No physical device access."""
import argparse
from pathlib import Path
import socket
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from session import probe, check

COMMANDS = [
    ("PING", ["PONG"]),
    ("CAPS", ["RAM 1"]),
    ("IGPU SESSION", ["SESSION id=0 max=24 ready=0"]),
    ("IGPU NEXT 1 base", ["ERROR session-not-ready"]),
    ("IGPU NEXT 2 low", ["ERROR session-not-ready"]),
    ("IGPU DETACH", ["ERROR session-not-ready"]),
    ("IGPU HEAD", ["IGPU STOP probe-first", "DONE igpu"]),
    ("IGPU PROBE", ["IGPU STOP not-tgl", "DONE igpu"]),
    ("IGPU SESSION", ["SESSION id=0 max=24 ready=0"]),
    ("IGPU NEXT 1 base", ["ERROR session-not-ready"]),
    ("QUIT", ["BYE"]),
]


def vm(stage, log):
    with log.open("x") as f, socket.socket() as server:
        server.bind(("127.0.0.1", 0))
        server.listen(1)
        server.settimeout(55)
        with probe.vm(stage, server.getsockname()[1], log.with_suffix(".console")):
            c, addr = server.accept()
            with c, c.makefile("rb") as stream:
                check(addr[0] == "127.0.0.1", "unexpected address")
                c.settimeout(15)
                for cmd, replies in [(None, ["READY pillm-nuc/1"]), *COMMANDS]:
                    if cmd is not None:
                        print(">", cmd, file=f, flush=True)
                        c.sendall((cmd + "\n").encode())
                    for expected in replies:
                        reply = stream.readline(256)
                        print(reply.decode("ascii"), end="", file=f, flush=True)
                        check(reply == (expected+"\n").encode(), "unexpected reply")
    print("SESSION_VM_OK")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("stage", type=Path)
    p.add_argument("log", type=Path)
    args = p.parse_args()
    vm(args.stage, args.log)

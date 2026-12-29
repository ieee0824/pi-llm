"""One deliberate cold reset for the paired, idle RAM GPU lab.

No boot-variable changes or automatic reset retries. With --next-efi, wait
for the launched RAM client and leave it running after the readiness check.
"""
from argparse import ArgumentParser
from contextlib import ExitStack
from dataclasses import dataclass
from pathlib import Path
import re
import struct
import sys
import time

sys.path.insert(0, str(Path(__file__).resolve().parent))
import serve
from serve import check

HOST = (serve.HOST[0], 24041)
DOMAIN = b"pi-llm/uefi/cold-reset/2\0"


@dataclass(frozen=True)
class State:
    count: int
    idle: bool
    current: int
    first: int
    next_boot: str

    def allowed(self, expected, observed=None):
        required = None if self.first == self.current else f"{self.current:04x}/{self.first:04x}"
        return (self.idle and self.count == expected and self.next_boot == "none"
                and observed == required)


def line(stream):
    raw = stream.readline(257)
    check(raw.endswith(b"\n") and len(raw) <= 256, "incomplete NUC reply")
    return raw[:-1].decode("ascii")


def ask(conn, stream, request):
    conn.sendall((request+"\n").encode("ascii"))
    return line(stream)


def status(conn, stream):
    check(line(stream) == "READY pillm-nuc/1", "not the pi-llm RAM application")
    check(ask(conn, stream, "PING") == "PONG" and ask(conn, stream, "CAPS") == "RAM 1",
          "RAM application unavailable")
    receipt = re.fullmatch(r"SESSION id=(0|[1-9][0-9]?) max=24 ready=([01])",
                           ask(conn, stream, "IGPU SESSION"))
    check(receipt and int(receipt[1]) <= 24, "unknown GPU session")
    reply = ask(conn, stream, "RESTART STATUS")
    s = re.fullmatch(r"RESTART id=(0|[1-9][0-9]?) idle=([01]) current=([0-9a-f]{4}) "
                     r"first=([0-9a-f]{4}) next=(none|[0-9a-f]{4})", reply)
    check(s and s[1] == receipt[1], "restart unavailable or boot state unreadable")
    state = State(int(s[1]), s[2]=="1", int(s[3],16), int(s[4],16), s[5])
    if state.idle:
        check((int(receipt[2]) == 1) == bool(state.count), "inconsistent receipt")
    print(reply, flush=True)
    return state


def signature(challenge, key, state, observed=None):
    m = re.fullmatch(r"CHALLENGE cold id=(0|[1-9][0-9]?) boot=([0-9a-f]{4}) "
                     r"first=([0-9a-f]{4}) nonce=([0-9a-f]{64}) key=([0-9a-f]{64})", challenge)
    check(m and state.allowed(int(m[1]), observed) and int(m[2],16) == state.current
          and int(m[3],16) == state.first,
          "state changed, no reset signed")
    nonce = bytes.fromhex(m[4])
    check(nonce != bytes(32) and bytes.fromhex(m[5]) == key.public_key().public_bytes_raw(),
          "pairing or challenge mismatch")
    return key.sign(DOMAIN + nonce + struct.pack("<BHH", state.count, state.current, state.first))


def issue(conn, stream, state, expected, key, observed=None):
    check(state.allowed(expected, observed), "session or USB priority changed, not restarting")
    suffix = "" if observed is None else f" OBSERVED {observed}"
    challenge = ask(conn, stream, f"RESTART COLD {expected}{suffix}")
    signed_reply = signature(challenge, key, state, observed)
    conn.sendall(signed_reply)
    reply = line(stream)
    check(reply == f"RESTARTING cold id={expected}", "reset not acknowledged, do not retry")
    print(reply, flush=True)


def on_listener(listener, expected, key, timeout, observed=None):
    listener.settimeout(timeout)
    conn, addr = listener.accept()
    with conn, conn.makefile("rb") as stream:
        check(addr[0] == serve.NUC, "unexpected peer")
        conn.settimeout(20)
        state = status(conn, stream)
        if expected is None or not state.allowed(expected, observed):
            cmd = "IGPU DETACH" if state.count else "DETACH"
            if state.idle:
                check(ask(conn, stream, cmd) == "DETACHED", "detach failed")
            check(expected is None, "session, recovery or USB priority check failed")
            return
        issue(conn, stream, state, expected, key, observed)


def main(argv):
    p = ArgumentParser(description=__doc__, allow_abbrev=False)
    action = p.add_mutually_exclusive_group(required=True)
    action.add_argument("--restart-status", action="store_true", help="inspect and detach only")
    action.add_argument("--restart", type=int, metavar="COMPLETED_ID",
                        help="request one cold reset at the specified session count (0..24)")
    p.add_argument("--observed-boot", metavar="CURRENT/FIRST",
                   help="only after observing unattended USB boot despite differing option numbers")
    p.add_argument("--next-efi", type=Path, help="offer one checked image after reset and verify READY")
    p.add_argument("--sha256")
    p.add_argument("--timeout", type=int, default=180)
    a = p.parse_args(argv)
    if not 1 <= a.timeout <= 3600 or a.restart is not None and not 0 <= a.restart <= 24:
        p.error("invalid timeout or session")
    if ((a.next_efi is None) != (a.sha256 is None)) or a.restart_status and a.next_efi:
        p.error("use --next-efi PATH --sha256 HEX only with --restart ID")
    if a.observed_boot is not None and (a.restart is None or not re.fullmatch(
            r"[0-9a-f]{4}/[0-9a-f]{4}", a.observed_boot)):
        p.error("--observed-boot needs --restart and two observed four-digit hex numbers")
    blob = serve.application(a.next_efi, a.sha256) if a.next_efi else None
    key = serve.signer(serve.DEFAULT) if a.restart is not None else None
    with ExitStack() as stack:
        if blob:
            boot = stack.enter_context(serve.listener(serve.HOST))
        with serve.listener(HOST) as app:
            on_listener(app, a.restart, key, a.timeout, a.observed_boot)
            if blob:
                begin = time.monotonic()
                serve.start_ram(boot, app, key, blob, a.timeout, since=begin)
                conn, addr = app.accept()
                with conn:
                    check(addr[0] == serve.NUC, "unexpected peer after reset")
                    serve.resume(conn)
                print(f"Next RAM application ready and detached after {time.monotonic()-begin:.3f} s.")
            elif a.restart is not None:
                print("再起動指示を受理しました。次の署名付きEFIは通常のLAN起動で送れます。")


if __name__ == "__main__":
    try:
        main(sys.argv[1:])
    except (OSError, ValueError, KeyError) as e:
        sys.exit(f"再起動の手順を停止しました。再起動指示の自動再送はありません（{e}）。")

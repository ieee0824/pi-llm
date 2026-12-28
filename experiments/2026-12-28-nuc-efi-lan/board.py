"""One-time check on the dedicated LAN. No model or graphics job is submitted."""
import socket
import time
from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "nuc/lanboot"))
import serve
from serve import check

# Files previously booted directly from this USB, never selected by a client.
SAMPLES = [
    ("esp6", "9124ff0c88e05edd0f1e15d42759ce44014052c06f7cfeb49b413831747f3a1e"),
    ("esp7", "3b2b5623f3006f5680b205cbf1fbf19e0252f54a314a481483cd50f69634d089"),
]


def listener(address):
    s = socket.socket()
    s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    s.bind(address)
    s.listen(1)
    s.settimeout(1500)
    return s


def accept(server):
    c, addr = server.accept()
    if addr[0] != serve.NUC:
        c.close()
        raise ValueError("unexpected peer")
    c.settimeout(60)
    return c


def app(s, head):
    with accept(s) as c, c.makefile("rb") as f:
        def expect(text):
            reply = f.readline(128)
            check(reply == (text+"\n").encode(), f"expected {text}, got {reply!r}")
            print(text, flush=True)

        def ask(cmd, *answers):
            print(">", cmd, flush=True)
            c.sendall((cmd+"\n").encode())
            for text in answers:
                expect(text)

        expect("READY pillm-nuc/1")
        ask("PING", "PONG")
        ask("CAPS", "RAM 1")
        # No PROBE, WAKE, mapping or payload. Check the unarmed command
        # handler only. The second firmware added support for this verb.
        if head:
            ask("IGPU HEAD", "IGPU STOP probe-first", "DONE igpu")
        else:
            ask("IGPU HEAD", "ERROR model")
        ask("QUIT", "BYE")


def run():
    key = serve.signer(serve.DEFAULT)
    samples = [serve.application(ROOT/"build/nuc/igpu-uefi"/name/"EFI/BOOT/BOOTX64.EFI", sha)
               for name, sha in SAMPLES]
    with listener(serve.HOST) as boot, listener((serve.HOST[0], 24041)) as child:
        print("Waiting for the paired NUC on the direct link", flush=True)
        for i, blob in enumerate(samples):
            with accept(boot) as c:
                start = time.monotonic()
                serve.transfer(c, key, blob)
            sent = time.monotonic()
            child.settimeout(90)
            app(child, bool(i))
            print(f"transfer_s={sent-start:.3f} child_through_bye_s={time.monotonic()-sent:.3f}", flush=True)
            boot.settimeout(90)
        with accept(boot) as c, c.makefile("rb") as f:
            serve.challenge(f, key)
        print("LAN launcher ready again", flush=True)
        print("BOARD_LANBOOT_OK", flush=True)


if __name__ == "__main__":
    run()

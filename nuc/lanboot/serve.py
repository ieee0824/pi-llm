"""Pair once, then offer one explicitly selected pi-llm EFI to the direct NUC."""
import argparse
from contextlib import ExitStack, contextmanager
import hashlib
import os
from pathlib import Path
import re
import select
import socket
import stat
import struct
import sys
import time

from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

HOST = ("10.0.2.100", 24042)
NUC = "10.0.2.15"
DOMAIN = b"pi-llm/uefi/lanboot/1\0"
DEFAULT = Path.home() / "Library/Application Support/pi-llm/lanboot"
MAX = 32 * 1024 * 1024


def check(ok, message):
    if not ok:
        raise ValueError(message)


def create(directory):
    """Create new files exclusively. The firmware build reads only 'public'."""
    directory.mkdir(mode=0o700, parents=True, exist_ok=False)
    key = Ed25519PrivateKey.generate()
    for name, data, mode in (("private", key.private_bytes_raw(), 0o600),
                             ("public", key.public_key().public_bytes_raw(), 0o644)):
        fd = os.open(directory/name, os.O_WRONLY | os.O_CREAT | os.O_EXCL, mode)
        with os.fdopen(fd, "wb") as f:
            f.write(data)
            f.flush()
            os.fsync(f.fileno())
    print("Public key", directory / "public")


def signer(directory):
    perms = directory.lstat()
    check(stat.S_ISDIR(perms.st_mode) and perms.st_uid == os.getuid()
          and not perms.st_mode & 0o077, "expected a private key directory (0700)")
    fd = os.open(directory / "private", os.O_RDONLY | os.O_NOFOLLOW)
    with os.fdopen(fd, "rb") as f:
        info = os.fstat(fd)
        check(stat.S_ISREG(info.st_mode) and info.st_size == 32 and info.st_nlink == 1
              and info.st_uid == os.getuid() and not info.st_mode & 0o077,
              "expected a private signing key (0600)")
        key = Ed25519PrivateKey.from_private_bytes(f.read())
    check(key.public_key().public_bytes_raw() == (directory / "public").read_bytes(),
          "pairing keys do not match")
    return key


def application(path, expected):
    check(re.fullmatch(r"[0-9a-f]{64}", expected), "need a SHA-256 digest")
    with path.open("rb") as f:
        blob = f.read(MAX+1)
    check(65536 <= len(blob) <= MAX, "bad EFI length")
    check(hashlib.sha256(blob).hexdigest() == expected, "unexpected EFI digest")
    pe = struct.unpack_from("<I", blob, 60)[0]
    check(blob[:2] == b"MZ" and 64 <= pe <= len(blob)-96 and
          blob[pe:pe+6] == b"PE\0\0\x64\x86" and blob[pe+24:pe+26] == b"\x0b\x02" and
          blob[pe+92:pe+94] == b"\x0a\0" and b"READY pillm-nuc/1" in blob
          and b"NUC RAM waiting for model" in blob, "not a pi-llm x64 RAM EFI")
    return blob


def challenge(stream, key):
    greeting = stream.readline(181)
    m = re.fullmatch(rb"READY pillm-lanboot/1 ([0-9a-f]{64}) ([0-9a-f]{64})\n", greeting)
    check(m is not None, "unrecognized launcher")
    nonce, public = (bytes.fromhex(x.decode()) for x in m.groups())
    check(nonce != bytes(32), "bad challenge")
    check(key.public_key().public_bytes_raw() == public, "different NUC pairing")
    return nonce


def manifest(key, nonce, blob):
    prefix = struct.pack("<I", len(blob)) + hashlib.sha256(blob).digest()
    return prefix + key.sign(DOMAIN + nonce + prefix)


def transfer(conn, key, blob):
    """The peer can give a challenge only. File selection happened locally."""
    conn.settimeout(120)
    with conn.makefile("rb") as stream:
        nonce = challenge(stream, key)
        header = manifest(key, nonce, blob)
        conn.sendall(header)
        check(stream.readline(129) == f"SEND efi {len(blob)}\n".encode(), "manifest rejected")
        conn.sendall(blob)
        digest = header[4:36].hex()
        check(stream.readline(129) == f"VERIFIED {digest}\n".encode(), "EFI not verified")
        print(f"Verified in NUC RAM bytes={len(blob)} sha256={digest}", flush=True)


def resume(conn):
    """A detached RAM client keeps its model. Hand the next connection to pillm."""
    conn.settimeout(15)
    with conn.makefile("rb") as stream:
        check(stream.readline(128) == b"READY pillm-nuc/1\n", "not a pi-llm client")
        for cmd, reply in [(b"PING", b"PONG"), (b"CAPS", b"RAM 1")]:
            conn.sendall(cmd+b"\n")
            check(stream.readline(128) == reply+b"\n", "cannot resume the RAM client")
        conn.sendall(b"STATUS\n")
        state = stream.readline(128)
        check(re.fullmatch(rb"MODEL (?:none|QW4[1B] [0-9]+ [0-9a-f]{8}) [a-z0-9-]+\n", state),
              "invalid model status")
        conn.sendall(b"DETACH\n")
        check(stream.readline(128) == b"DETACHED\n", "could not detach")
    # This is a hint only. The inference client checks the resident slot
    # on its own connection before skipping any kernel configuration.
    print(state.decode("ascii").rstrip(), flush=True)


@contextmanager
def listener(address):
    with socket.socket() as s:
        s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        s.bind(address)
        s.listen(1)
        yield s


def offer(directory, path, expected, timeout, reuse=False):
    blob = application(path, expected)
    key = signer(directory)
    check(0 < timeout <= 86400, "timeout must be 1..86400 seconds")
    with ExitStack() as stack:
        boot = stack.enter_context(listener(HOST))
        sockets = [boot]
        if reuse:
            sockets.append(stack.enter_context(listener((HOST[0], 24041))))
        print(f"Waiting for {NUC} on {HOST[0]}:{HOST[1]}  {path.name}", file=sys.stderr, flush=True)
        respond(sockets, NUC, key, blob, timeout)


def respond(sockets, peer, key, blob, timeout):
    ready, _, _ = select.select(sockets, [], [], timeout)
    check(ready, "timed out waiting for NUC")
    server = ready[0]
    conn, addr = server.accept()
    with conn:
        check(addr[0] == peer, "unexpected peer")
        if server is sockets[0]:
            # The normal CLI opens the second port immediately after this
            # process exits. Drop our temporary listener before booting.
            if len(sockets) == 2:
                sockets[1].close()
            transfer(conn, key, blob)
            return "boot"
        resume(conn)
        return "resume"


def start_ram(launch, app, key, blob, timeout, *, since=None):
    """Queue a verified RAM client for the caller. Never repeat a reset or model upload."""
    print("Waiting for the paired NUC launcher", flush=True)
    if since is not None:
        ready = select.select([launch, app], [], [], timeout)[0]
        check(ready == [launch], "missing or ambiguous launcher after reset")
        print(f"Next launcher connected after {time.monotonic()-since:.3f} s", flush=True)
    respond([launch], NUC, key, blob, timeout)
    if since is not None:
        print(f"Next EFI verified after {time.monotonic()-since:.3f} s", flush=True)
    # VERIFIED precedes LoadImage/StartImage. The firmware can come back
    # before the child connects. Only that case merits one identical offer.
    ready = select.select([app, launch], [], [], min(timeout, 150))[0]
    if ready == [launch]:
        print("Launcher returned before application. Offering same EFI once.", flush=True)
        respond([launch], NUC, key, blob, 10)
        ready = select.select([app, launch], [], [], min(timeout, 150))[0]
    check(ready == [app], "missing or ambiguous application after EFI verification")


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--keys", type=Path, default=DEFAULT)
    sub = p.add_subparsers(dest="cmd", required=True)
    sub.add_parser("pair", help="create a fresh local key pair once")
    for action in ("check", "serve"):
        q = sub.add_parser(action)
        q.add_argument("efi", type=Path)
        q.add_argument("--sha256", required=True)
        if action == "serve":
            q.add_argument("--timeout", type=int, default=1500)
            q.add_argument("--resume", action="store_true",
                           help="also recognize a running RAM application and preserve its model")
    a = p.parse_args()
    if a.cmd == "pair":
        create(a.keys)
    elif a.cmd == "check":
        application(a.efi, a.sha256)
        signer(a.keys)
        print("Local key and EFI checked")
    else:
        offer(a.keys, a.efi, a.sha256, a.timeout, a.resume)


if __name__ == "__main__":
    try:
        main()
    except KeyboardInterrupt:
        sys.exit("待ち受けを中止しました。")
    except (ValueError, OSError) as e:
        sys.exit(f"LAN boot stopped ({e})")

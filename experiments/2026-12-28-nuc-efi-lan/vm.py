"""Boot two different pi-llm applications from the same read-only virtual USB."""
import argparse
import contextlib
import hashlib
import os
from pathlib import Path
import shutil
import socket
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parents[1] / "nuc/lanboot"))
import serve
from serve import check


def listen():
    s = socket.socket()
    s.bind(("127.0.0.1", 0))
    s.settimeout(60)
    s.listen(1)
    return s


def accepted(s):
    c, a = s.accept()
    check(a[0] == "127.0.0.1", "non-loopback VM")
    c.settimeout(65)
    return c


@contextlib.contextmanager
def vm(stage, loader, app, console, *, reboot=False, display=None, skipped_first=False, smt=False, memory_mib=1024):
    q = Path(shutil.which("qemu-system-x86_64")).resolve()
    nc = shutil.which("nc")
    check(nc and Path(nc).is_absolute(), "need netcat")
    rom = Path(os.environ.get("NUC_QEMU_DATA", q.parents[1]/"share/qemu"))
    code = Path(os.environ.get("NUC_OVMF_CODE", rom/"edk2-x86_64-code.fd"))
    template = Path(os.environ.get("NUC_OVMF_VARS", rom/"edk2-i386-vars.fd"))
    lan = "user,id=lan,restrict=on"
    for s, port in ((loader, 24042), (app, 24041)):
        lan += f",guestfwd=tcp:10.0.2.100:{port}-cmd:{nc} 127.0.0.1 {s.getsockname()[1]}"
    with tempfile.TemporaryDirectory() as tmp, console.open("xb") as output:
        nv = Path(tmp)/"vars.fd"
        shutil.copyfile(template, nv)
        cmd = [str(q), *([] if reboot else ["-no-reboot"]), "-nodefaults", "-machine", "q35",
               "-accel", "tcg,thread=single", "-cpu", "max,vendor=GenuineIntel" if smt else "max",
               "-smp", "4,sockets=1,cores=2,threads=2" if smt else "1", "-m", str(memory_mib),
               "-monitor", "none", "-serial", "stdio", "-display", "none",
               *(["-vga", "std", "-qmp", f"unix:{display},server=on,wait=off"] if display
                 else ["-vga", "none"]),
               "-drive", f"if=pflash,format=raw,unit=0,readonly=on,file={code}",
               "-drive", f"if=pflash,format=raw,unit=1,file={nv}",
               "-drive", f"if=none,id=esp,file=fat:{stage.resolve()},format=raw,readonly=on",
               "-device", "qemu-xhci,id=xhci", "-device", "usb-storage,bus=xhci.0,drive=esp,bootindex=1",
               "-netdev", lan, "-device", "virtio-net-pci,romfile=,netdev=lan,bootindex=2"]
        if skipped_first:
            # Empty, read-only virtual media at the front of BootOrder.
            disk = Path(tmp)/"empty.img"
            with disk.open("xb") as empty:
                empty.truncate(8*1024*1024)
            cmd += ["-drive", f"if=none,id=empty,file={disk},format=raw,readonly=on",
                    "-device", "usb-storage,bus=xhci.0,drive=empty,bootindex=0"]
        child = subprocess.Popen(cmd, stdin=subprocess.DEVNULL, stdout=output, stderr=subprocess.STDOUT)
        try:
            yield
        finally:
            if child.poll() is None:
                child.terminate()
                try:
                    child.wait(5)
                except subprocess.TimeoutExpired:
                    child.kill()
                    child.wait()


def deny(sock, key, blob):
    # These are intentionally invalid responses sent only to this local TCG VM.
    stale = None
    for case, reason in [("size", "size"), ("bad-signature", "signature"),
                         ("wrong-key", "signature"),
                         ("replay", "signature"), ("corrupt", "digest")]:
        with accepted(sock) as conn, conn.makefile("rb") as stream:
            nonce = serve.challenge(stream, key)
            header = serve.manifest(key, nonce, blob)
            if case == "size":
                stale = header
                header = bytes(4)+header[4:]
            elif case == "bad-signature":
                header = header[:-1]+bytes([header[-1] ^ 1])
            elif case == "wrong-key":
                header = serve.manifest(serve.Ed25519PrivateKey.generate(), nonce, blob)
            elif case == "replay":
                check(stale != header, "reused challenge")
                header = stale
            conn.sendall(header)
            if case == "corrupt":
                check(stream.readline(100) == f"SEND efi {len(blob)}\n".encode(), "before corruption")
                bad = bytearray(blob)
                bad[-1] ^= 1
                conn.sendall(bad)
            result = stream.readline(100)
            check(result == f"REJECT {reason}\n".encode(), f"unexpected {case} reply {result[:80]!r}")
            print("denied", case, reason, flush=True)


def program(sock, head):
    with accepted(sock) as conn, conn.makefile("rb") as f:
        def expect(answer):
            line = f.readline(1024)
            check(line == (answer+"\n").encode(), f"expected {answer}, got {line[:90]!r}")
            print(answer, flush=True)

        def request(cmd, *answers):
            print(">", cmd, flush=True)
            conn.sendall((cmd+"\n").encode())
            for a in answers:
                expect(a)
        expect("READY pillm-nuc/1")
        request("PING", "PONG")
        request("CAPS", "RAM 1")
        request("IGPU PROJECT", "IGPU STOP probe-first", "DONE igpu")
        if head:
            request("IGPU HEAD", "IGPU STOP probe-first", "DONE igpu")
        else:
            request("IGPU HEAD", "ERROR model")
        conn.sendall(b"IGPU PROBE\n")
        for _ in range(16):
            line = f.readline(1024)
            check(line.startswith(b"IGPU "), "unsupported probe")
            if line == b"IGPU STOP not-tgl\n":
                print("IGPU STOP not-tgl", flush=True)
                expect("DONE igpu")
                break
        else:
            raise ValueError("probe did not stop")
        request("QUIT", "BYE")


def run(a):
    key = serve.signer(a.keys)
    loader = a.stage / "EFI/BOOT/BOOTX64.EFI"
    cfg = a.stage / "nuc.cfg"
    check(key.public_key().public_bytes_raw() in loader.read_bytes(), "VM public key mismatch")
    check(cfg.read_bytes() == b"ram tcp 10.0.2.15 10.0.2.100 24041\n", "wrong VM profile")
    def hashes():
        return [hashlib.sha256(p.read_bytes()).hexdigest() for p in (loader, cfg)]
    before = hashes()
    print("USB before", *before, flush=True)
    samples = [serve.application(Path(p), sha) for p, sha in (a.project, a.head)]
    check(samples[0] != samples[1], "cannot prove change")
    with listen() as boot, listen() as app, vm(a.stage, boot, app, a.console):
        if not a.valid_only:
            deny(boot, key, samples[0])
        for i, blob in enumerate(samples):
            with accepted(boot) as conn:
                serve.transfer(conn, key, blob)
            program(app, bool(i))
        with accepted(boot) as conn, conn.makefile("rb") as stream:
            serve.challenge(stream, key)
        print("LAN launcher ready again", flush=True)
    check(before == hashes(), "stage changed")
    print("USB after", *hashes(), flush=True)
    print("LANBOOT_OK", flush=True)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("stage", type=Path)
    p.add_argument("keys", type=Path)
    p.add_argument("console", type=Path)
    p.add_argument("--project", nargs=2, required=True, metavar=("EFI", "SHA256"))
    p.add_argument("--head", nargs=2, required=True, metavar=("EFI", "SHA256"))
    p.add_argument("--valid-only", action="store_true")
    run(p.parse_args())

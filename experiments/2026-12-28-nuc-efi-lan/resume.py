"""Run the CLI hand-off from a signed CPU EFI twice, without a model upload."""
from pathlib import Path
import argparse
import subprocess
import vm
from vm import serve, check

ROOT = Path(__file__).resolve().parents[2]
SHA = "034fefac788be38c09c65710205faa9d2c0ae83681a52890febf079976e6e6a5"


def ping(addr):
    p = subprocess.run([str(ROOT/"build/pillm"), "nuc", "listen", "--ram",
                        "--peer", "127.0.0.1", "--addr", "%s:%d" % addr,
                        "--ping", "--timeout", "45s"],
                       capture_output=True, text=True, timeout=55)
    report = p.stdout + p.stderr
    print(report.strip(), flush=True)
    check(p.returncode == 0 and "NUC MODEL none " in report, "CLI hand-off failed")


def test(a):
    key = serve.signer(a.keys)
    blob = serve.application(a.cpu, SHA)
    loader = a.stage/"EFI/BOOT/BOOTX64.EFI"
    check(key.public_key().public_bytes_raw() in loader.read_bytes(), "wrong test key")
    local = "127.0.0.1"
    with vm.listen() as boot, serve.listener((local, 0)) as app, vm.vm(a.stage, boot, app, a.console):
        address = app.getsockname()
        check(serve.respond([boot, app], local, key, blob, 60) == "boot", "expected cold boot")
        print("CPU boot", flush=True)
        ping(address)
        with serve.listener(address) as restored:
            check(serve.respond([boot, restored], local, key, blob, 60) == "resume", "expected detached")
        ping(address)
        with serve.listener(address) as final:
            final.settimeout(45)
            with vm.accepted(final) as conn, conn.makefile("rb") as f:
                check(f.readline(128) == b"READY pillm-nuc/1\n", "bad app")
                conn.sendall(b"QUIT\n")
                check(f.readline(128) == b"BYE\n", "no BYE")
        with vm.accepted(boot) as conn, conn.makefile("rb") as f:
            serve.challenge(f, key)
        print("CPU_LAN_RESUME_OK", flush=True)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    for arg in ("stage", "keys", "cpu", "console"):
        p.add_argument(arg, type=Path)
    test(p.parse_args())

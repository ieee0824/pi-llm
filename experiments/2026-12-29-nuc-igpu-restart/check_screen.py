"""Inspect the virtual display at the first signed-image challenge, before any RAM app."""
from argparse import ArgumentParser
from hashlib import sha256
import json
from pathlib import Path
import socket
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/"2026-12-28-nuc-efi-lan"))
import vm
from vm import serve, check


def dump(path, target):
    with socket.socket(socket.AF_UNIX) as sock:
        sock.settimeout(10)
        sock.connect(str(path))
        with sock.makefile("rb") as f:
            check("QMP" in json.loads(f.readline()), "missing QMP greeting")
            for cmd in ({"execute":"qmp_capabilities"},
                        {"execute":"screendump", "arguments":{"filename":str(target)}}):
                sock.sendall(json.dumps(cmd).encode()+b"\n")
                while True:
                    result = json.loads(f.readline())
                    if "event" not in result:
                        check("return" in result, "QMP failed")
                        break


def measure(ppm):
    header, dims, maximum, rgb = ppm.split(b"\n",3)
    w,h = map(int,dims.split())
    check((header,maximum)==(b"P6",b"255") and w>=640 and h>=480 and len(rgb)==w*h*3,
          "unexpected virtual screen")
    # OVMF uses 8x19 cells. The banner, SNP address and connected status
    # occupy three rows by the time the challenge reaches the host.
    xs,ys = [],[]
    for i in range(0,len(rgb),3):
        if any(rgb[i:i+3]):
            xs.append((i//3)%w)
            ys.append((i//3)//w)
    check(len(xs)>100, "blank screen, expected LAN banner")
    print(f"{w}x{h} lit={len(xs)} bbox={min(xs)},{min(ys)}..{max(xs)},{max(ys)} "
          f"right_strip={sum(x>=w*9//10 for x in xs)} lower_half={sum(y>=h//2 for y in ys)}",
          flush=True)
    return (max(xs)<w*9//10 and max(ys)<h//2 and min(ys)<h//4
            and max(xs)-min(xs)<8*62 and 2*19<=max(ys)-min(ys)<3*19)


def run(a):
    key = serve.signer(a.keys)
    with TemporaryDirectory(dir="/tmp") as tmp:
        qmp = Path(tmp)/"vm.sock"
        screen = Path(tmp)/"screen.ppm"
        with vm.listen() as boot, vm.listen() as app, vm.vm(a.stage, boot, app, a.console, display=qmp):
            with vm.accepted(boot) as conn, conn.makefile("rb") as f:
                serve.challenge(f,key)
                dump(qmp,screen)
                print("loader_sha256="+sha256((a.stage/"EFI/BOOT/BOOTX64.EFI").read_bytes()).hexdigest())
                clean = measure(screen.read_bytes())
                if not a.baseline:
                    check(clean,"pixels outside launcher log rows")
                    console = a.console.read_bytes()
                    logs = console[console.index(b"PILLM LAN waiting"):].splitlines()
                    check(len(logs)==3 and logs[1].startswith(b"NUC SNP ") and
                          logs[2]==b"NUC TCP connected", "unexpected launch logs")
    print("BASELINE" if a.baseline else "SCREEN_VM_OK")


if __name__=="__main__":
    p = ArgumentParser(description=__doc__)
    p.add_argument("stage",type=Path)
    p.add_argument("keys",type=Path)
    p.add_argument("console",type=Path)
    p.add_argument("--baseline", action="store_true")
    run(p.parse_args())

"""One TCG VM. Only an ephemeral loopback socket is forwarded to the guest."""
import argparse
from board import fixtures
import os
from pathlib import Path
import re
import select
import shutil
import socket
import subprocess
import tempfile
import time


def launch(root, log, cpu=False):
    qemu = Path(shutil.which("qemu-system-x86_64")).resolve()
    rom = Path(os.environ.get("NUC_QEMU_DATA", qemu.parents[1] / "share/qemu"))
    code = Path(os.environ.get("NUC_OVMF_CODE", rom / "edk2-x86_64-code.fd")).resolve()
    template = Path(os.environ.get("NUC_OVMF_VARS", rom / "edk2-i386-vars.fd")).resolve()
    with (tempfile.TemporaryDirectory() as tmp, socket.socket() as server,
          log.open("xb") as stream):
        variables = Path(tmp) / "vars.fd"
        shutil.copyfile(template,variables)
        server.bind(("127.0.0.1",0))
        server.listen(1)
        port = server.getsockname()[1]
        service = 24041 if cpu else 24042
        fwd = f"user,id=lan,restrict=on,guestfwd=tcp:10.0.2.100:{service}-tcp:127.0.0.1:{port}"
        nic = 'virtio-net-pci' if cpu else 'e1000'
        args = [str(qemu), "-nodefaults", "-no-reboot", "-machine", "q35", "-accel", "tcg,thread=single",
                "-cpu","max","-smp","1","-m","3072","-display","none","-vga","none",
                "-smbios","type=1,product=PILLM-VM", "-monitor","none","-serial","stdio",
                "-drive",f"if=pflash,format=raw,unit=0,readonly=on,file={code}",
                "-drive",f"if=pflash,format=raw,unit=1,file={variables}",
                "-drive",f"if=none,id=esp,file=fat:{root.resolve()},format=raw,readonly=on",
                "-device","qemu-xhci,id=xhci","-device","usb-storage,bus=xhci.0,drive=esp,bootindex=1",
                "-netdev",fwd,"-device",f"{nic},romfile=,netdev=lan,bootindex=2"]
        print("starting", "cpu" if cpu else "gpu", flush=True)
        p = subprocess.Popen(args,stdin=subprocess.PIPE,stdout=stream,stderr=subprocess.STDOUT)
        sent = False
        end = time.monotonic() + (60 if cpu else 420)
        answer = b""
        peer = None
        try:
            while p.poll() is None and time.monotonic() < end:
                text = log.read_bytes()
                if b"boot error:" in text or b"Kernel panic" in text or b"UEFI PANIC" in text:
                    raise ValueError(text[-650:])
                # Exercise both the unattended default and the CPU hotkey.
                if cpu and b"Default in 6 seconds" in text and not sent:
                    p.stdin.write(b"c")
                    p.stdin.flush()
                    sent = True
                # guestfwd opens its loopback connection at QEMU startup.
                # Keep watching the firmware console until the guest writes.
                ready, _, _ = select.select([peer or server], [], [], .25)
                if not ready:
                    continue
                if peer is None:
                    peer, _ = server.accept()
                else:
                    packet = peer.recv(1024)
                    if not packet:
                        peer.close()
                        peer = None
                    else:
                        answer += packet
                        print("wire",packet[:120],flush=True)
                        if len(answer) > 65536:
                            raise ValueError("oversize reply")
                        if cpu:
                            if answer == b"READY pillm-nuc/1\n":
                                peer.sendall(b"PING\nCAPS\nQUIT\n")
                            if answer.endswith(b"BYE\n"):
                                if (answer != b"READY pillm-nuc/1\nPONG\nRAM 1\nBYE\n"
                                        or b"PILLM selected CPU" not in text
                                        or b"NUC RAM waiting for model" not in text):
                                    raise ValueError(answer)
                                print("CPU_RAM_VM_OK")
                                return
                        elif answer == b"PILLM-GPU/1 VM\n":
                            peer.sendall(fixtures(root.parent))
            if p.poll() is None:
                raise TimeoutError("TCG guest timeout")
            text = log.read_bytes()
            for marker in (b"PILLM selected GPU", b"PILLM INIT", b"vm=yes", b"PILLM LAN", b"PILLM DRIVER",
                           b"PILLM NO GPU",b"PILLM ICD LINKED",b"PILLM TGL COMPILED",b"PILLM TGL DP4A",b"PILLM TGL PREFILL",b"PILLM VM received 65680 bytes",b"PILLM VM POOL_OK jobs=96",b"PILLM HALT VM_OK"):
                if marker not in text:
                    raise ValueError((marker, text[-600:]))
            evidence = re.findall(rb"PILLM ISA (head|dot|gate) (head[1-4]|gate16) dp4a=(\d+) mad_float=(\d+)", text)
            expected = [(p, b"head%d"%n) for p in (b"head", b"dot") for n in range(1,5)]
            expected.append((b"gate", b"gate16"))
            if ([(p,k) for p,k,_,_ in evidence] != expected or
                    any((p != b"head" and int(d)==0) or int(m)!=0 for p,_,d,m in evidence)):
                raise ValueError(("unexpected Intel instruction selection",evidence))
            if p.returncode or answer != b"PILLM-GPU/1 VM\nFIXTURES_OK bytes=65680\n" or b"PROBE_OK" in text or cpu:
                raise ValueError((answer, p.returncode))
            print("RAM_VM_OK")
        finally:
            if peer is not None:
                peer.close()
            if p.poll() is None:
                p.terminate()
                try:
                    p.wait(timeout=5)
                except TimeoutError:
                    p.kill()
                    p.wait()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root", type=Path)
    parser.add_argument("log", type=Path)
    parser.add_argument("--cpu", action="store_true")
    args = parser.parse_args()
    launch(args.root,args.log,args.cpu)

"""Model-free UEFI tests with Bochs 3.1, its OVMF and a private serial PTY."""
import argparse
import hashlib
import os
from pathlib import Path
import pty
import select
import subprocess
import time
import tty

TGL = "tigerlake"
CPUS = (TGL, "corei7_skylake_x", "broadwell_ult")
PORTS = ("yword","ybyte","zword","zbyte","zwordpf","zbytepf")


def exercise(bx, efi, folder, cpu, *, triple=False, swap=False, extra=None, timeout=120, check_result=None):
    if not __debug__:
        raise RuntimeError("enable assertions")
    bx = bx.resolve()
    folder.mkdir(parents=True, exist_ok=False)
    esp = folder/"media"
    (esp/"EFI/BOOT").mkdir(parents=True)
    data = efi.read_bytes()
    print("CPU",cpu,"EFI",hashlib.sha256(data).hexdigest(),flush=True)
    (esp/"EFI/BOOT/BOOTX64.EFI").write_bytes(data)
    (esp/"nuc.cfg").write_text("ram serial\n")
    master, slave = pty.openpty()
    tty.setraw(slave)
    (folder/"vm.cfg").write_text(f"""config_interface: textconfig
display_library: nogui
memory: guest=768, host=512
cpu: model={cpu}, count=1:2:2, ips=100000000, reset_on_triple_fault=0, ignore_bad_msrs=1
romimage: file={bx}/bios/OVMF/RELEASEX64_OVMF.fd, address=0xffc00000
vgaromimage: file={bx}/bios/VGABIOS-lgpl/VGABIOS-lgpl-latest.bin
fw_cfg: enabled=1
ata0-master: type=disk, mode=vvfat, path=media, journal=disk.redolog
boot: disk
com1: enabled=1, mode=term, dev={os.ttyname(slave)}
log: boot.log
panic: action=fatal
error: action=report
info: action=report
debug: action=ignore
""")
    with (folder/"out.log").open("xb") as log, (folder/"serial.log").open("xb") as trace:
        proc=subprocess.Popen([bx/"bochs","-q","-f","vm.cfg"],cwd=folder,
                              stdin=subprocess.DEVNULL,stdout=log,stderr=subprocess.STDOUT)
        buf=b""
        def read():
            nonlocal buf
            deadline=time.monotonic()+timeout
            while b"\n" not in buf:
                if proc.poll() is not None or time.monotonic()>deadline:
                    raise RuntimeError(f"guest stopped or timed out, see {folder}")
                if select.select([master],[],[],.4)[0]:
                    part=os.read(master,4096)
                    trace.write(part)
                    trace.flush()
                    buf+=part
            one,buf=buf.split(b"\n",1)
            return one.rstrip(b"\r").decode(errors="replace")

        def ask(cmd, expected=None):
            os.write(master,cmd.encode()+b"\n")
            line=read()
            print(cmd,"->",line,flush=True)
            if expected is not None:
                assert line==expected, (cmd,line,expected)
            return line
        try:
            boot=[]
            for _ in range(60):
                s=read()
                if s.startswith("NUC "):
                    boot.append(s)
                    print(s,flush=True)
                if s.startswith("NUC FAIL "):
                    raise RuntimeError(s)
                if s=="READY pillm-nuc/1":
                    break
            else:
                raise RuntimeError("UEFI did not start")
            assert "NUC MP total=4 enabled=4" in boot
            ask("PING","PONG")
            ask("CAPS","RAM 1")
            state=ask("VSTATE")
            assert state.startswith("VSTATE 1 0 1 ")
            ask("POOLCHECK","POOL OK")
            success="VNNICHECK 72 61824" if swap else "VNNICHECK 63 54096" if triple else "VNNICHECK 54 46368"
            ask("VNNICHECK", (check_result or success) if cpu==TGL else "ERROR vnni unavailable")
            if extra is not None:
                extra(ask, cpu)
            ask("VSTATE",state)
            if cpu==TGL:
                cases=[(port,2) for port in PORTS]
                if triple or swap:
                    cases.extend([("zwordpf",3),("zword3",3)])
                if swap:
                    cases.extend(("zswap", n) for n in (1,2,3,4))
                for port,n in cases:
                    cmd=f"MICRO {port} {n} hot"
                    reply=ask(cmd).split()
                    assert reply[:4]==cmd.split() and len(reply)==7 and int(reply[4])>0
                    assert tuple(map(int,reply[5:]))==(4096 if port.startswith("z") else 2048,33)
            else:
                ask("MICRO zword 1 hot","ERROR micro vector")
            ask("MICROCHECK","MICROCHECK 80 27440 90")
            ask("VSTATE",state)
            ask("QUIT","BYE")
            assert read()=="NUC PASS"
            print("PASS",flush=True)
        finally:
            if proc.poll() is None:
                proc.terminate()
                try:
                    proc.wait(timeout=3)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait()
            os.close(slave)
            os.close(master)


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("bochs",type=Path,help="source tree with the compiled bochs binary")
    p.add_argument("efi",type=Path)
    p.add_argument("folder",type=Path)
    p.add_argument("--cpu",choices=CPUS,default=TGL)
    p.add_argument("--triple",action="store_true")
    p.add_argument("--swap",action="store_true")
    a=p.parse_args()
    exercise(a.bochs,a.efi,a.folder,a.cpu,triple=a.triple,swap=a.swap)

"""Boot the signed Qwen4 EFI inside a restricted VM, then test page resume."""
import argparse
import contextlib
import hashlib
from pathlib import Path
import socket
import sys

HERE=Path(__file__).resolve().parent
sys.path[:0]=[str(HERE),str(HERE.parent/"2026-12-28-nuc-efi-lan")]
import vm as lab
from channel import Channel, CHUNK, FRAME, COUNT, MANIFEST, page
from fetch import CACHE
from layout import require


@contextlib.contextmanager
def connect(listener,log):
    with lab.accepted(listener) as c,contextlib.closing(Channel(c,log)) as q:
        c.settimeout(150)
        yield q


def run(a):
    image=lab.serve.application(a.efi,a.sha)
    key=lab.serve.signer(a.keys)
    first=page(CACHE,0,MANIFEST.read_bytes())
    require(len(first)==CHUNK,"page size")
    def fingerprint():
        f=a.stage/"EFI/BOOT/BOOTX64.EFI"
        return hashlib.sha256(f.read_bytes()).hexdigest()
    before=fingerprint()
    with a.log.open("x") as f, lab.listen() as loader, lab.listen() as tcp:
        with lab.vm(a.stage,loader,tcp,a.console):
            with lab.accepted(loader) as conn:
                lab.serve.transfer(conn,key,image)
            print("Q4 EFI",a.sha,"loader",before,"pages",COUNT,file=f,flush=True)
            with connect(tcp,f) as q:
                n,state,wide=q.hello(vm=True,run_check=False)
                require(n==0,"previous image")
                require(not q.memory(n)["runtime"],"unexpected runtime")
                q.ask("STATUS","MODEL none scalar")
                q.ask("Q4 PUT 0","ERROR Q4 check required")
                q.ask("Q4 CHECK",f"Q4 CHECK 80 {wide}")
                q.state(state)
                q.ask("Q4 ASK 1 0 123","ERROR Q4 incomplete")
                for i in [1, -1, 64, 2**64, "00", "0 4"]:
                    q.ask(f"Q4 PUT {i}","ERROR Q4 offset")
                q.ask("Q4 PUT 0",f"Q4 SEND 0 {CHUNK}")
                q.sock.sendall(first[:8192])
                q.sock.shutdown(socket.SHUT_RDWR)
            print("Q4 interrupted, expecting page 0",flush=True)
            with connect(tcp,f) as q:
                require(q.hello(vm=True)==(0,state,wide),"partial page committed")
                corrupt=bytearray(first)
                corrupt[-1]^=1
                q.upload(0,corrupt,rejected=True)
                require(q.status(vm=True)==(0,wide,1),"corrupt page committed")
                del corrupt
                print("Q4 bad digest rejected",flush=True)
                q.upload(0,first)
                require(q.status(vm=True)==(1,wide,1),"page was not accepted")
                q.ask("DETACH","DETACHED")
            print("Q4 first page valid, reconnecting",flush=True)
            with connect(tcp,f) as q:
                require(q.hello(vm=True)==(1,state,wide),"lost page")
                require(q.memory(1)["allocated_bytes"]==CHUNK,"allocation")
                q.ask("Q4 PUT 0","ERROR Q4 offset")
                q.ask("Q4 ASK 1 0 123","ERROR Q4 incomplete")
                q.ask("LOAD 1 00000000","ERROR Q4 active")
                q.ask("IGPU SESSION","SESSION id=0 max=24 ready=0")
                q.ask("Q4 PUT 1",f"Q4 SEND 1 {CHUNK}")
                # Interrupt after a full, acknowledged frame in the next
                # chunk. The temporary data may never advance STATUS.
                q.sock.sendall(bytes(FRAME))
                q.line(f"Q4 RECEIVED {CHUNK+FRAME}")
                q.sock.shutdown(socket.SHUT_RDWR)
            with connect(tcp,f) as q:
                require(q.hello(vm=True)==(1,state,wide),"resume advanced on incomplete chunk")
                require(q.memory(1)["allocated_bytes"]==CHUNK,"page leak")
                print("Q4 resumed at the last complete page",flush=True)
                q.state(state)
                q.ask("QUIT","BYE")
            with lab.accepted(loader) as conn, conn.makefile("rb") as stream:
                lab.serve.challenge(stream,key)
        require(before==fingerprint() and hashlib.sha256(a.efi.read_bytes()).hexdigest()==a.sha,
                "loader or EFI changed")
        print("Q4_VM_OK",a.sha,file=f)
        print("Q4_VM_OK",a.sha,flush=True)


if __name__=="__main__":
    ap=argparse.ArgumentParser(description=__doc__)
    ap.add_argument("stage",type=Path)
    ap.add_argument("keys",type=Path)
    ap.add_argument("efi",type=Path)
    ap.add_argument("sha")
    ap.add_argument("console",type=Path)
    ap.add_argument("log",type=Path)
    run(ap.parse_args())

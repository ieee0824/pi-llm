"""Check token egress, synchronous boundaries and a dropped link in QEMU."""
import argparse
from pathlib import Path
import socket
import sys
HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/"2026-12-28-nuc-efi-lan"))
import vm as lab


def run(stage,log):
    with log.open("x") as f,socket.socket() as s:
        s.bind(("127.0.0.1",0))
        s.listen(1)
        s.settimeout(55)
        # guestfwd must create a new host socket on every guest connect.
        with lab.listen() as loader,lab.vm(stage,loader,s,log.with_suffix(".console")):
            for drop in (True,False):
                conn,address=s.accept()
                with conn,conn.makefile("rb") as stream:
                    if address[0]!="127.0.0.1":
                        raise RuntimeError("not loopback")
                    conn.settimeout(25)

                    def read(want):
                        line=stream.readline(512)
                        print(line.decode("ascii").rstrip(),file=f,flush=True)
                        if line!=(want+"\n").encode():
                            raise ValueError((line,want))

                    def send(cmd):
                        print(">",cmd,file=f,flush=True)
                        conn.sendall((cmd+"\n").encode())

                    read("READY pillm-nuc/1")
                    send("TXCHECK")
                    read("TX first")
                    if drop:
                        # No final receive or DETACH. The next socket must
                        # start idle and never return a previous response.
                        conn.shutdown(socket.SHUT_RDWR)
                        continue
                    read("TX second")
                    read("TX done 1 1")
                    for _ in range(3):
                        send("TXCHECK")
                        read("TX first")
                        read("TX second")
                        read("TX done 1 1")
                        send("PING")
                        read("PONG")
                    send("TXSTATS")
                    read("TXSTATS 0 0 0 0")
                    send("QUIT")
                    read("BYE")
    print("TX_VM_OK")


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("stage",type=Path)
    p.add_argument("log",type=Path)
    a=p.parse_args()
    run(a.stage,a.log)

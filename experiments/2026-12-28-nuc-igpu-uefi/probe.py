"""One native EFI probe over the isolated cable or a diskless TCG VM."""
import argparse
import contextlib
import os
from pathlib import Path
import re
import shutil
import socket
import subprocess
import tempfile

HOST = ("10.0.2.100",24041)
NUC = "10.0.2.15"

def check(ok, *args):
    if not ok:
        raise ValueError(args)

ACK = "IGPU ACK gt=00000001 render=00000001 after_gt=00000000 after_render=00000000"
REFERENCE = "524288,-524272,0"

def choice(rows):
    entries = [s for s in rows if s.startswith("IGPU RANGE ")]
    check(len(entries) == 6, "range count")
    for n, row in enumerate(entries):
        m = re.fullmatch(r"IGPU RANGE index=(\d+) zero=(\d+) present=(\d+) same=(\d+) sequential=(\d+)", row)
        check(m and int(m[1]) == n, "missing window")
        counts = list(map(int,m.groups()[1:]))
        check(all(0 <= v <= 98 for v in counts) and sum(counts[:2])<=98, "window counts")
    summary, = [s for s in rows if s.startswith("IGPU CHOICE ")]
    m = re.fullmatch(r"IGPU CHOICE free=([01]) linear=([01]) stolen=([01])",summary)
    check(m, "classification")
    if m[1] == "1":
        return "free"
    if m[2] == "1":
        check(entries[-1]=="IGPU RANGE index=5 zero=0 present=98 same=1 sequential=98","display not linear")
        return "screen"
    return "none"

def simd_expected():
    xs=(-32768,32767,0,1,-1,15,-99,127,128,-129,1024,-1025,87,-42,23456,-23456,
        777,-333,299,-159,2376,-117,32001,-30123,321,-89,10000,2,-16383,16384,430,-71)
    def coeff(r,c):
        return (((13*r+7*c) ^ (r*c//4) ^ (c//2) ^ (r*c//32)) & 15)-8
    return [sum(coeff(r,c)*a for c,a in enumerate(xs)) for r in range(16)]

def check_eu(rows):
    proof, = [s for s in rows if s.startswith("IGPU EU ")]
    check(re.fullmatch(r"IGPU EU marks=45550001,45550002,45550003,45550004 rows=16 x0=16 x1=16 weights=16 dot=16 first=[0-9a-f]{8}(,[0-9a-f]{8}){3}",proof),"incomplete EU proof",proof)
    expected=simd_expected()
    check(len(set(expected))==16,"fixture")
    check("IGPU SIMD values="+",".join(map(str,expected)) in rows, "EU mismatch")

def check_map(rows, execute, path=None, count=0, simd=False, sample=None, head=False, head_report=None,
              *, previous_csb=0x7007):
    strip = path == "screen"
    label = ("dot" if execute else "strip") if strip else ("alu" if execute else "map")
    if head and execute:
        label = "head"
    elif simd and execute:
        label = "project" if sample is not None else "simd"
    check(rows[-1] == "IGPU OK " + label, "native GPU stopped", rows[-1])
    check(rows.count(ACK) == 2, "power or release changed")
    if path:
        check(choice(rows) == path, "unexpected mapping path")
    else:
        check(any(re.fullmatch(r"IGPU GGTT witness=1 scans=[1-5] occupied=[0-4] sq=0000", row)
                  for row in rows), "window missing")
    if strip:
        check("IGPU DISPLAY words=98304 restored=1" in rows, "pixels not restored")
        check(f"IGPU RESERVED pages={96*count} until=poweroff" in rows, "retention")
    else:
        check(not any(s.startswith(("IGPU DISPLAY ", "IGPU RESERVED ")) for s in rows), "unexpected strip")
    image, = [s for s in rows if s.startswith("IGPU IMAGE ")]
    base = "00780000" if strip else "[468ac]0000000"
    match = re.fullmatch(r"IGPU IMAGE bytes=393216 window="+base+r" tail=(\d+) reference=" + REFERENCE, image)
    check(match and 0 < int(match[1]) <= 16384 - 128 and int(match[1]) % 64 == 0, "layout", image)
    bit = int(execute)
    check(f"IGPU MAP bound=96 detached=96 pinned=0 submitted={bit} drained={bit}" in rows, "mapping or cleanup")
    if execute:
        if head:
            if head_report is None:
                import vocab
                head_report = vocab.report
            head_report(rows)
        elif simd:
            check_eu(rows)
            if sample is not None:
                from tile import proof_lines
                actual = [s for s in rows if s.startswith(("IGPU TILE ", "IGPU SCORES ", "IGPU DIFF "))]
                check(actual == proof_lines(sample), "independent projection mismatch", actual)
        check(any(s.startswith("IGPU TRACE fault=00000000 ") for s in rows), "GPU fault")
        check("IGPU RESULT values=" + REFERENCE + " tags=51573431,51573431,51573431" in rows, "signed dot products")
        engine, = [s for s in rows if s.startswith("IGPU ENGINE ")]
        state = {k:int(v,16) for k,v in re.findall(r"([a-z0-9_]+)=([0-9a-f]{8})",engine)}
        check(state["status"] & 0x4000009f == 1 and state["mi"] & 0x200
              and state["csb"] not in (previous_csb,0xffffffff), "not idle", engine)
        check(state["head"] == state["tail"] == int(match[1]), "incomplete ring", engine)
    else:
        check(not any(s.startswith(("IGPU ENGINE", "IGPU RESULT")) for s in rows), "unexpected submission")

def run(conn, log, mode, ring=False, surface=False, eu=False, sample=None, full=False, head_report=None,
        session=None):
    head = mode == "head"
    conn.settimeout(180 if head else 30)
    with conn.makefile("rb") as wire:
        def line():
            b = wire.readline(2049)
            check(len(b)<=2048 and b.endswith(b"\n"),"missing reply")
            s=b[:-1].decode("ascii")
            check(s.isprintable() and s,"control byte")
            print(s,flush=True)
            print(s,file=log,flush=True)
            return s
        def send(cmd):
            print("> "+cmd, file=log,flush=True)
            conn.sendall((cmd+"\n").encode())
        def simple(cmd,answer):
            send(cmd)
            check(line()==answer, cmd)
        def gather(action):
            send("IGPU "+action)
            if action in ("PROJECT", "HEAD") and sample is not None:
                kind = "head" if action == "HEAD" else "tile"
                check(line() == f"SEND {kind} {len(sample)}", "wrong upload size")
                conn.sendall(sample)
            result=[]
            for _ in range(192 if head and head_report else 64 if head else 32):
                s=line()
                if s=="DONE igpu":
                    return result
                check(s.startswith("IGPU "),s)
                result.append(s)
            raise ValueError("reply limit")
        check(line()=="READY pillm-nuc/1","unexpected application")
        simple("PING","PONG")
        simple("CAPS","RAM 1")
        if session is not None:
            check(head and head_report is not None, "invalid GPU session")
            if session.open(send, line, simple, gather):
                return
        if mode=="exit":
            simple("QUIT","BYE")
            return
        if mode=="vm":
            if full:
                check(gather("HEAD")==["IGPU STOP probe-first"],"unarmed HEAD")
            if eu:
                for op in ("SIMD", "PROJECT"):
                    check(gather(op)==["IGPU STOP probe-first"],"unarmed "+op)
            if surface:
                for op in ("SCAN","STRIP","DOT"):
                    check(gather(op)==["IGPU STOP probe-first"],"unarmed "+op)
            if ring:
                for op in ("ALU","MAP"):
                    check(gather(op)==["IGPU STOP probe-first"],"unarmed "+op)
            check(gather("WAKE")==["IGPU STOP probe-first"],"unarmed")
            check(gather("PROBE")[-1]=="IGPU STOP not-tgl","foreign device")
            check(gather("WAKE")==["IGPU STOP probe-first"],"not rejected")
            if ring:
                for op in ("MAP","ALU"):
                    check(gather(op)==["IGPU STOP probe-first"],"foreign "+op)
            if full:
                check(gather("HEAD")==["IGPU STOP probe-first"],"unarmed HEAD")
            if eu:
                for op in ("SIMD", "PROJECT"):
                    check(gather(op)==["IGPU STOP probe-first"],"foreign "+op)
            if surface:
                for op in ("STRIP","DOT","SCAN"):
                    check(gather(op)==["IGPU STOP probe-first"],"foreign "+op)
        else:
            probe=gather("PROBE")
            check(probe[-1]=="IGPU OK probe" and
                  any(s.startswith("IGPU PCI id=9a788086 revclass=030000") for s in probe),"not the TGL GPU")
            simd=mode in ("simd", "project")
            launch = mode.upper()
            if simd or head:
                mode="screen"
            if mode in ("scan","screen","free"):
                check("IGPU STATUS gt=00000000 render=00000000 " in "\n".join(probe),"busy")
                survey=gather("SCAN")
                check(survey[-1]=="IGPU OK scan" and survey.count(ACK)==1,"scan")
                selected=choice(survey)
                if mode!="scan":
                    check(selected==mode,"refusing this path",selected)
                    for i in range(1,5):
                        run_alu=i==4
                        if mode=="screen":
                            op=(launch if simd or head else "DOT") if run_alu else "STRIP"
                        else:
                            op="ALU" if run_alu else "MAP"
                        result=gather(op)
                        if run_alu and session is not None and result[-1:] == ["IGPU OK head"]:
                            check_map(result,True,mode,i,simd,sample,head,head_report)
                            session.more(send,line,simple,gather)
                            return
                        if run_alu or result[-1].startswith("IGPU STOP"):
                            if run_alu or any(s.startswith("IGPU RESERVED ") or "pinned=1" in s for s in result):
                                simple("PING","PONG")
                                simple("QUIT","BYE")
                        check_map(result,run_alu,mode,i,simd,sample,head,head_report)
                    return
            if mode in ("map","alu"):
                check("IGPU STATUS gt=00000000 render=00000000 " in "\n".join(probe),"active")
                if mode=="alu":
                    result=gather("ALU")
                    if any(s.startswith("IGPU MAP ") and ("submitted=1" in s or "pinned=1" in s) for s in result):
                        simple("PING","PONG")
                        simple("QUIT","BYE")
                    check_map(result,True)
                    return
                for _ in range(3):
                    check_map(gather("MAP"),False)
                after=gather("PROBE")
                stable=("IGPU PCI ","IGPU BAR ","IGPU GOP ","IGPU SA ","IGPU GGC ","IGPU GMADR ")
                check(after[-1]=="IGPU OK probe" and
                      [s for s in probe if s.startswith(stable)]==[s for s in after if s.startswith(stable)]
                      and "IGPU STATUS gt=00000000 render=00000000 " in "\n".join(after),"post-map check")
            if mode=="wake":
                check("IGPU STATUS gt=00000000 render=00000000 " in "\n".join(probe),"active")
                for _ in range(3):
                    rows=gather("WAKE")
                    check(rows[-1]=="IGPU OK wake" and
                          "IGPU ACK gt=00000001 render=00000001 after_gt=00000000 after_render=00000000" in rows,
                          "wake or release")
                    rcs,=[s for s in rows if s.startswith("IGPU RCS ")]
                    data={k:int(v,16) for k,v in re.findall(r"([a-z0-9_]+)=([0-9a-f]{8})",rcs)}
                    check(data["t0"]!=data["t1"],"stationary timestamp")
                final=gather("PROBE")
                check(final[-1]=="IGPU OK probe","postflight")
                stable=("IGPU PCI ","IGPU BAR ","IGPU GOP ","IGPU SA ","IGPU GGC ","IGPU GMADR ")
                check([s for s in probe if s.startswith(stable)]==[s for s in final if s.startswith(stable)],
                      "firmware configuration changed")
                check("IGPU STATUS gt=00000000 render=00000000 " in "\n".join(final),"active after")
        simple("PING","PONG")
        if mode=="vm":
            simple("QUIT","BYE")

@contextlib.contextmanager
def vm(stage,port,console):
    q=Path(shutil.which("qemu-system-x86_64")).resolve()
    rom=Path(os.environ.get("NUC_QEMU_DATA", q.parents[1]/"share/qemu"))
    code=Path(os.environ.get("NUC_OVMF_CODE",rom/"edk2-x86_64-code.fd"))
    template=Path(os.environ.get("NUC_OVMF_VARS",rom/"edk2-i386-vars.fd"))
    with tempfile.TemporaryDirectory() as tmp, console.open("xb") as output:
        nv=Path(tmp)/"vars.fd"
        shutil.copyfile(template,nv)
        p=subprocess.Popen([str(q),"-no-reboot","-nodefaults","-machine","q35",
            "-accel","tcg,thread=single","-cpu","max","-smp","1","-m","1024",
            "-monitor","none","-serial","stdio","-display","none","-vga","none",
            "-drive",f"if=pflash,format=raw,unit=0,readonly=on,file={code}",
            "-drive",f"if=pflash,format=raw,unit=1,file={nv}",
            "-drive",f"if=none,id=esp,file=fat:{stage.resolve()},format=raw,readonly=on",
            "-device","qemu-xhci,id=xhci","-device","usb-storage,bus=xhci.0,drive=esp,bootindex=1",
            "-netdev",f"user,id=lan,restrict=on,guestfwd=tcp:{HOST[0]}:{HOST[1]}-tcp:127.0.0.1:{port}",
            "-device","virtio-net-pci,romfile=,netdev=lan,bootindex=2"],
            stdin=subprocess.DEVNULL,stdout=output,stderr=subprocess.STDOUT)
        try:
            yield
        finally:
            if p.poll() is None:
                p.terminate()
                try:p.wait(5)
                except subprocess.TimeoutExpired:
                    p.kill()
                    p.wait()

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("mode",choices=("vm","probe","wake","map","alu","exit","scan","free","screen","simd","project","head"))
    p.add_argument("log", type=Path)
    p.add_argument("--stage", type=Path)
    p.add_argument("--ring", action="store_true", help="exercise native-ring refusal in OVMF")
    p.add_argument("--surface", action="store_true", help="exercise native-surface refusal in OVMF")
    p.add_argument("--eu", action="store_true", help="exercise native-eu refusal in OVMF")
    p.add_argument("--head", action="store_true", help="exercise native-head refusal in OVMF")
    p.add_argument("--tile", type=Path, help="fixed 28 KiB sample made by tile.py")
    a=p.parse_args()
    check((a.mode == "project") == (a.tile is not None), "project requires --tile")
    sample = None
    if a.tile is not None:
        from tile import validate
        sample = a.tile.read_bytes()
        validate(sample)
    if a.mode == "head":
        import vocab
        sample = vocab.inputs()
    virtual=a.mode=="vm"
    a.eu |= a.head
    check(not (a.ring or a.surface or a.eu) or virtual, "feature flags are for the VM only")
    check(virtual==(a.stage is not None),"only VM needs a stage")
    with a.log.open("x") as log, socket.socket() as server:
        server.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1)
        server.bind(("127.0.0.1",0) if virtual else HOST)
        server.listen(1)
        server.settimeout(55 if virtual else 1500)
        print("Listening",server.getsockname(),flush=True)
        with (vm(a.stage,server.getsockname()[1],a.log.with_suffix(".console"))
              if virtual else contextlib.nullcontext()):
            conn,addr=server.accept()
            with conn:
                check(addr[0]==("127.0.0.1" if virtual else NUC),"unexpected address")
                run(conn,log,a.mode,a.ring or a.surface or a.eu,a.surface or a.eu,a.eu,sample,a.head)
    print("NATIVE_OK",a.mode,flush=True)

if __name__=="__main__":
    main()

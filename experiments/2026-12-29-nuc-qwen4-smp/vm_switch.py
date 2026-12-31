"""Signed one-boot change from the #46 or first SMP image to its successor."""
import argparse
import hashlib
from pathlib import Path
import sys

HERE=Path(__file__).resolve().parent
sys.path[:0]=[str(HERE),str(HERE.parent/"2026-12-29-nuc-qwen-moe")]
import switch
from verify_boot import lab,connect,require


def run(a, *, vm_key=None, handoff=None, extra=None):
    a.from_line = a.from_line or a.from_long
    require(not a.expect_emit or a.from_line, "EMIT probe requires a LINE predecessor")
    # Only loopback sockets and empty guests. No resident model is discarded.
    if vm_key is None:
        key,blob=switch.signed_image(a.new,a.sha)
    else:
        key,blob=vm_key,lab.serve.application(a.new,a.sha)
        manifest=switch.channel.MANIFEST.read_bytes()
        require(a.sha!=switch.OLD_SHA and b"Q4 SMP 2" in blob
                and len(manifest)==switch.channel.COUNT*32 and manifest in blob
                and hashlib.sha256(manifest).hexdigest()==switch.PAGE_SHA,
                "different Q4 candidate or manifest")
        require(key.public_key().public_bytes_raw() in (a.stage/"EFI/BOOT/BOOTX64.EFI").read_bytes(),
                "wrong VM launcher")
    previous=lab.serve.application(a.old,a.old_sha)
    loader=a.stage/"EFI/BOOT/BOOTX64.EFI"
    before=hashlib.sha256(loader.read_bytes()).hexdigest()
    with a.log.open("x") as log,lab.listen() as launch,lab.listen() as app:
        with lab.vm(a.stage,launch,app,a.console,smt=True, memory_mib=2560 if a.from_long else 1024):
            with lab.accepted(launch) as conn:
                lab.serve.transfer(conn,key,previous)
            print("Origin",a.old_sha,"loader",before,file=log,flush=True)
            if handoff is not None:
                handoff(launch,app,key,blob,log,vm=True)
            else:
                switch.switch(launch,app,key,blob,log,vm=True,from_smp1=a.from_smp1,from_smp2=a.from_smp2,
                              from_prefix=a.from_prefix, from_batch=a.from_batch, from_q8=a.from_q8,
                              from_joint=a.from_joint, from_block=a.from_block, from_expert=a.from_expert, from_mixer=a.from_mixer, from_decode=a.from_decode, from_line=a.from_line and not a.from_long, from_long=a.from_long)
            with connect(app,log) as q:
                n,state,wide=q.hello(vm=True)
                require(n==0,"unexpected pages")
                q.ask("Q4 MODE","Q4 MODE base 1 0")
                q.ask("Q4 PACKED","Q4 PACKED 0 0")
                q.ask("Q4 PACK","ERROR Q4 incomplete")
                q.ask("Q4 MODE pall 4 1","ERROR Q4 pack required")
                has_mixer = a.from_mixer or a.from_decode or a.from_line
                if a.from_line:
                    q.ask("Q4 STRIDE", "Q4 STRIDE 1")
                    if a.expect_emit:
                        q.ask("Q4 EMIT", "Q4 EMIT 1")
                        q.ask("Q4 EMIT LAST", "ERROR Q4 no stats")
                        q.ask("Q4 MODE tx-qp-nt-ar-bc-du16-tvfast 4 0", "ERROR Q4 config")
                        q.ask("Q4 MODE tx-tx-fc-du16-tvfast 4 0", "ERROR Q4 config")
                    q.ask("Q4 TEST q3-x-tvfast 4 line-lite", "ERROR Q4 config")
                    q.ask("Q4 TEST qp-x-tvfast 4 walk-lite", "ERROR Q4 config")
                    q.ask("Q4 MODE qs-nt-ar-bc-du16-tvfast 4 0", "ERROR Q4 config")
                    for tag in ("DENSE", "LINE"):
                        q.ask("Q4 "+tag+" PACK", "ERROR Q4 incomplete")
                if a.from_decode or a.from_line:
                    q.ask("Q4 STREAM", "Q4 STREAM 1")
                    q.ask("Q4 STREAM INFO", "Q4 STREAM INFO 0 0")
                    for kind in ("EXPERTS", "ROUTERS"):
                        q.ask("Q4 STREAM "+kind, "ERROR Q4 incomplete")
                    q.ask("Q4 TEST du16-tvfast 4 stream-lite", "ERROR Q4 config")
                    q.ask("Q4 MODE wu16-tvfast 4 0", "ERROR Q4 config")
                if has_mixer:
                    q.ask("Q4 DECODE", "Q4 DECODE 1")
                    q.ask("Q4 DECODE LAST", "ERROR Q4 no stats")
                    q.ask("Q4 TEST x-tvfast 4 decode-lite", "ERROR Q4 config")
                    q.ask("Q4 MODE x-tvfast 4 0", "ERROR Q4 config")
                if a.from_expert or has_mixer:
                    q.ask("Q4 MIXER", "Q4 MIXER 1")
                    q.ask("Q4 MIXER LAST", "ERROR Q4 no stats")
                    q.ask("Q4 TEST tvfast 4 hc-lite", "ERROR Q4 config")
                    for op in ("mixq4", "mixb4", "mix4"):
                        q.ask("Q4 PREFILL " + op, "ERROR Q4 prefill")
                if a.from_block or a.from_expert or has_mixer:
                    q.ask("Q4 EXPERT", "Q4 EXPERT 1")
                    q.ask("Q4 EXPERT LAST", "ERROR Q4 no stats")
                    q.ask("Q4 TEST kp-tvfast 4 q8k", "ERROR Q4 config")
                    q.ask("Q4 MODE kp-tvfast 4 0", "ERROR Q4 config")
                if a.from_joint or a.from_block or a.from_expert or has_mixer:
                    q.ask("Q4 BLOCK4", "Q4 BLOCK4 1")
                    for op in ("share4", "quad4", "both4"):
                        q.ask("Q4 PREFILL " + op, "ERROR Q4 prefill")
                    q.ask("Q4 TEST tvfast 4 block4", "ERROR Q4 config")
                if a.from_q8 or a.from_joint or a.from_block or a.from_expert or has_mixer:
                    q.ask("Q4 JOINT","Q4 JOINT 1")
                    q.ask("Q4 JOINT LAST","ERROR Q4 no stats")
                    q.ask("Q4 TEST j-tvfast 4 joint","ERROR Q4 config")
                    q.ask("Q4 MODE j-pfast 2 0","ERROR Q4 config")
                    q.ask("Q4 MODE r-vfast 4 0","ERROR Q4 pack required")
                if a.from_batch or a.from_q8 or a.from_joint or a.from_block or a.from_expert or has_mixer:
                    q.ask("Q4 Q8","Q4 Q8 1")
                    q.ask("Q4 PHASE","ERROR Q4 no stats")
                    q.ask("Q4 TEST tvfast 4 q8","ERROR Q4 config")
                    q.ask("Q4 PREFILL proj4","ERROR Q4 prefill")
                    q.ask("Q4 MODE vfast 4 0","ERROR Q4 pack required")
                if a.from_prefix or a.from_batch or a.from_q8 or a.from_joint or a.from_block or a.from_expert or has_mixer:
                    q.ask("Q4 PREFILL","Q4 PREFILL off 0 0")
                    q.ask("Q4 PREFILL off","Q4 PREFILL off 0 0")
                    q.ask("Q4 PREFILL pair4","ERROR Q4 prefill")
                    q.ask("Q4 PREFILL pair8","ERROR Q4 prefill")
                    q.ask("Q4 TEST pfast 4 prefill","ERROR Q4 config")
                if a.from_smp2 or a.from_prefix or a.from_batch or a.from_q8 or a.from_joint or a.from_block or a.from_expert or has_mixer:
                    q.ask("Q4 PREFIX", "Q4 PREFIX 0 0 0 0")
                    q.ask("Q4 PREFIX ON", "Q4 PREFIX 1 0 0 0")
                    q.ask("Q4 PREFIX on", "ERROR Q4 prefix")
                    q.ask("Q4 PREFIX OFF", "Q4 PREFIX 0 0 0 0")
                    q.ask("Q4 PREFIX TEST", "Q4 PREFIX TEST 66813952")
                    q.ask("Q4 PREFIX CLEAR", "Q4 PREFIX 0 0 0 0")
                    q.ask("Q4 MODE sfast 4 0","ERROR Q4 pack required")
                    q.state(state)
                for threads in (2,4):
                    command=f"Q4 TEST experts {threads} rows"
                    result=q.ask(command)
                    require(result.startswith(command+" 296 "),"row probe")
                    q.state(state)
                line=q.ask("Q4 TEST experts 4 pages")
                require(line.startswith("Q4 TEST experts 4 pages 2568 ") and
                        "jobs=5 work=[134,132,132,130]" in line, "pages and routes")
                q.state(state)
                q.ask("Q4 MODE experts 4 0","Q4 MODE experts 4 0")
                q.ask("Q4 ASK 1 0 123","ERROR Q4 incomplete")
                if a.from_long:
                    q.ask("Q4 LIMITS", "Q4 LIMITS 32768 1024")
                    q.ask("Q4 ASK 1 0" + " 248319"*32768, "ERROR Q4 incomplete")
                    q.ask("PING", "PONG")
                if extra is not None:
                    extra(q)
                    q.state(state)
                q.ask("DETACH","DETACHED")
            with connect(app,log) as q:
                require(q.hello(vm=True)==(0,state,wide),"different CPU state")
                q.ask("Q4 MODE","Q4 MODE experts 4 0")
                q.ask("QUIT","BYE")
            with lab.accepted(launch) as c,c.makefile("rb") as stream:
                lab.serve.challenge(stream,key)
        require(before==hashlib.sha256(loader.read_bytes()).hexdigest(),"changed launcher")
        require(a.sha==hashlib.sha256(a.new.read_bytes()).hexdigest(),"changed app")
        print("Q4_SWITCH_VM_OK",a.sha,file=log)
        print("Q4_SWITCH_VM_OK",a.sha,flush=True)


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("stage",type=Path)
    p.add_argument("old",type=Path)
    p.add_argument("new",type=Path)
    p.add_argument("sha")
    p.add_argument("console",type=Path)
    p.add_argument("log",type=Path)
    p.add_argument("--old-sha",default=switch.OLD_SHA)
    source=p.add_mutually_exclusive_group()
    source.add_argument("--from-smp1",action="store_true")
    source.add_argument("--from-smp2",action="store_true")
    source.add_argument("--from-prefix",action="store_true")
    source.add_argument("--from-batch",action="store_true")
    source.add_argument("--from-q8",action="store_true")
    source.add_argument("--from-joint",action="store_true")
    source.add_argument("--from-block",action="store_true")
    source.add_argument("--from-expert",action="store_true")
    source.add_argument("--from-mixer",action="store_true")
    source.add_argument("--from-decode",action="store_true")
    source.add_argument("--from-long",action="store_true")
    source.add_argument("--from-line",action="store_true")
    p.add_argument("--expect-emit",action="store_true")
    run(p.parse_args())

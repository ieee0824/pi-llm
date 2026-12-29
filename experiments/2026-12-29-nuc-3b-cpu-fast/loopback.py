"""No board access. Test both Go client invocations with one archived response."""
import json
from pathlib import Path
import re
import socket
import subprocess
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
import terminal as t
from terminal_tasks import RIVALS
from body_run import require


def interact(client,arm,profile):
    qs,n,refs=t.cases("warm")
    with (RIVALS/"runs/pair27/observations.jsonl").open() as f:
        row=next(json.loads(s) for s in f if json.loads(s)["arm"]=="M")
    args=t.arguments(arm)
    args[args.index("--addr")+1]="127.0.0.1:0"
    args[args.index("--peer")+1]="127.0.0.1"
    args[args.index("--timeout")+1]="10s"
    with subprocess.Popen([str(client),"nuc","listen",*args],stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE,stderr=subprocess.PIPE) as p:
        try:
            ready=p.stderr.readline()
            m=re.fullmatch(rb"NUC listening on 127\.0\.0\.1:(\d+)\n",ready)
            require(m,ready)
            p.stdin.write(t.commands(qs))
            p.stdin.flush()
            with socket.create_connection(("127.0.0.1",int(m[1])),timeout=3) as sock:
                with sock.makefile("rb") as reader:
                    def send(reply):
                        sock.sendall((reply+"\n").encode())
                    def exchange(expected,reply=None):
                        received=reader.readline().decode().rstrip("\n")
                        require(received==expected,(received,expected))
                        send(expected if reply is None else reply)
                    port="zswap" if arm=="Z" else "znext"
                    draft=t.DRAFT if arm=="Z" else profile["draft"]
                    send("READY pillm-nuc/1")
                    exchange("PING","PONG")
                    exchange("CAPS","RAM 1")
                    exchange("REUSE","REUSE 1")
                    exchange("STATUS",t.STATUS)
                    exchange("PORT "+port)
                    exchange("ATTENTION soft")
                    exchange("SWIGLU wide")
                    exchange("DRAFT "+draft.replace(":"," "))
                    if arm=="N":
                        exchange("AUX "+profile["aux"])
                    exchange("STATUS",t.STATUS)
                    exchange("VSTATE",t.core.STATE)
                    question=reader.readline().decode().rstrip("\n")
                    require(re.fullmatch(r":@[0-9a-f]{16}.*",question) and
                            question[18:]==t.core.keyframe(qs[0][1],n)[18:],"framing")
                    msgs=row["wire"]
                    send(msgs[0])
                    send(row["prefix"])
                    past=0
                    for index,msg in enumerate(msgs[1:-1]):
                        end=len(msgs[0].split())-1+index
                        while past<end:
                            past=min(past+16,end)
                            for layer in (6,12,18,24):
                                send(f"PROGRESS {past} {layer}")
                        send(msg)
                    send(msgs[-1])
                    for command,line in zip(t.core.REPORTS[:-1],row["replies"][:-1],strict=True):
                        exchange(command,line.replace("PORTS znext ","PORTS "+port+" "))
                    exchange("VSTATE",t.core.STATE)
                    exchange("DETACH","DETACHED")
            output,log=p.communicate(timeout=3)
            require(p.returncode==0 and output,log[-300:])
            sample,=list(t.parse(log,arm,qs,profile))
            result,_=t.core.verify_generation(sample,[],refs[1],qs[0][2],n,port,False)
            require(result["n"]==len(msgs)-2,"prediction count")
            return output
        finally:
            if p.poll() is None:
                p.kill()


if __name__=="__main__":
    cli=Path(sys.argv[1]).resolve()
    # Use the production constants read from the Go source for the mock.
    source=(HERE.parents[1]/"cmd/pillm/nuc_ports.go").read_text()
    profile={k.lower():v for k,v in re.findall(r'const nucFast(Aux|Draft) = "([^"]+)"',source)}
    require(interact(cli,"Z",profile)==interact(cli,"N",profile),"rendering")
    print("PASS real Go CLI, local recorded Z/N response, top two, state and detach")

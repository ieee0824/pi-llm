"""Measure WhiteMatter decode on a Pi Zero, using the Pi's 1 MHz timer."""
import argparse
import statistics
import subprocess
import sys
import time

MODES = ["baseline", "dual", "cache", "cache+dual"]


def parse(data):
    rows = data.splitlines()
    if len(rows)!=6 or rows[0]!="pi-llm / bench-v1" or rows[-1]!="[done]":
        raise ValueError("incomplete benchmark")
    times = []
    for i,line in enumerate(rows[1:5]):
        tag,mode,flags,us,errors = line.split()
        expected = 0x1005 if i>=2 else 0
        if tag!="mode" or int(mode,16)!=i or int(flags,16)&0x1005 != expected:
            raise ValueError(f"invalid ARM control flags: {line}")
        if int(errors,16) or not int(us,16):
            raise ValueError(f"token mismatch or timer error: {line}")
        times.append(int(us,16))
    return times


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--runs",type=int,default=3)
    args = parser.parse_args()
    if args.runs<1:
        parser.error("at least one run required")
    cmd = [sys.executable,"mac.py"]
    ping = subprocess.check_output(cmd+["--ping"],timeout=30)
    if b"ja-wm bench-v1" not in ping:
        sys.exit("Pi needs the bench-v1 WhiteMatter image")
    samples=[]
    for run in range(args.runs):
        data=subprocess.check_output(cmd+["--bench"],timeout=120,text=True)
        times=parse(data)
        samples.append(times)
        print(f"run {run+1}, 48 tokens, microseconds: {times}",flush=True)
    median=[statistics.median(column) for column in zip(*samples)]
    for name,t in zip(MODES,median):
        print(f"{name:12} {48e6/t:7.2f} tok/s  {median[0]/t:.2f}x",flush=True)

    usb_speed()


def usb_speed():
    # Measure end-to-end USB character delivery on the same two prompts as before.
    total=elapsed=0
    cmd = [sys.executable,"mac.py"]
    for prompt in ["ある日、黒猫は","昔々、あるところに、宇宙飛行士がいました。ある日、"]:
        start=time.monotonic()
        with subprocess.Popen(cmd+[prompt],stdout=subprocess.PIPE,encoding="utf8") as p:
            assert p.stdout.readline().strip()=="pi-llm / ja-wm"
            assert p.stdout.read(len(prompt))==prompt
            stamps=[]
            text=prompt
            while True:
                c=p.stdout.read(1)
                if not c or c=="\n": break
                stamps.append(time.monotonic())
                text+=c
            assert p.stdout.read().strip()=="[done]" and len(stamps)>1
        n=len(stamps)-1
        dt=stamps[-1]-stamps[0]
        total+=n
        elapsed+=dt
        print(text,flush=True)
        print(f"USB {n+1} new characters, first {stamps[0]-start:.3f}s, {n/dt:.2f} tok/s")
    print(f"USB combined {total/elapsed:.2f} tok/s")

if __name__=="__main__":
    main()

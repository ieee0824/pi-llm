"""Run on macOS with a connected ja-wm Pi after a fresh boot."""
from pathlib import Path
import subprocess
import sys
import time

out = Path("build/wm")
out.mkdir(exist_ok=True, parents=True)

def query(*args):
    start = time.monotonic()
    response = subprocess.check_output(
        [sys.executable, "mac.py", *args], timeout=90)
    print(response.decode("utf-8"), flush=True)
    print(f"{time.monotonic()-start:.3f} seconds",flush=True)
    return response

def story(data, prefix):
    text = data.decode("utf-8")
    assert text.startswith("pi-llm / ja-wm\r\n" + prefix)
    assert text.endswith("\r\n[done]\r\n")
    body = text.splitlines()[1]
    assert len(body)>len(prefix)
    print(f"{len(body)} characters total, {len(body)-len(prefix)} generated")

assert b"prompt-v1 ja-wm" in query("--ping")
startup = query("--replay")
story(startup,"ある日、小さなロボットは")
(out/"startup.txt").write_bytes(startup)
if (out/"kernel.log").exists():
    print("Boot matches QEMU:",startup == (out/"kernel.log").read_bytes(),flush=True)
for name,prefix in [("cat","ある日、黒猫は"),("space","昔々、あるところに、宇宙飛行士がいました。ある日、")]:
    data = query(prefix)
    story(data,prefix)
    (out/f"{name}.txt").write_bytes(data)
    assert subprocess.check_output([sys.executable,"mac.py","--replay"], timeout=90) == data
    print("Replay identical",flush=True)

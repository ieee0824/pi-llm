import subprocess
import time
import sys
from pathlib import Path

image, prefix = sys.argv[1:] or ("build/boot/kernel.img", "Once upon a time there was a little girl named Lily.")
log = Path("build/serial.log") if image == "build/boot/kernel.img" else Path(image).with_suffix(".log")
with log.open("wb") as out:
    p = subprocess.Popen(["qemu-system-arm", "-M", "raspi0", "-display", "none",
                          "-serial", "stdio", "-bios", image], stdout=out)
    try:
        for _ in range(3600 if "/hundred/" in image or "/merged/" in image else 1200):
            time.sleep(0.05)
            if p.poll() is not None or log.stat().st_size > 4096:
                break
            if b"[done]\r\n" in log.read_bytes():
                break
    finally:
        p.terminate()
        p.wait()
data = log.read_bytes()[:4096].decode("utf-8")
print(data)
name = "ja-wm45" if "/merged/" in image else "ja-wm100" if "/hundred/" in image else "ja-wm10" if "/ten/" in image else "ja-wm" if "/wm/" in image or "/fast/" in image else "stories260K" if prefix.isascii() else "ja-1M"
if prefix == "bench":
    assert data.startswith("pi-llm / bench-v1")
    assert data.count("mode ") == 4
    for i, line in enumerate(data.splitlines()[1:5]):
        mode,flags,us,errors = [int(x,16) for x in line.split()[1:]]
        assert mode == i and flags & 0x1005 == (0x1005 if i>=2 else 0)
        assert errors == 0 and us>0
else:
    assert data.startswith(f"pi-llm / {name}\r\n" + prefix)
assert len(data.split(prefix)[1]) > 20
assert data.endswith("[done]\r\n")
if prefix == "検証":
    marks = data.splitlines()[1][2:]
    assert set(marks) <= set("+-") and len(marks) >= 20
    print("FP32 vs INT8 top-1", marks.count("+"), "/", len(marks))
    assert marks.count("+") >= .9 * len(marks)

if name in ("ja-wm10","ja-wm100","ja-wm45") and prefix!="検証":
    import re
    assert len(data.splitlines()[1]) > len(prefix)
    stats = re.fullmatch(r"\[stats tokens=(\d+) us=(\d+)\]",data.splitlines()[2])
    assert stats and min(map(int,stats.groups()))>0

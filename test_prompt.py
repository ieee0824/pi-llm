import json
import sys
from pathlib import Path
from mac import prompt_frame

merged = "--merged" in sys.argv
hundred = "--hundred" in sys.argv or merged
ten = "--ten" in sys.argv or hundred
wm = "--wm" in sys.argv or ten
ja = "--ja" in sys.argv or wm
text = "ある日、小さなロボットは森の中で青い花を見つけました。" if ja else "A little robot lived in Tokyo and wanted to find a friend."
if wm:
    text = "昔々、あるところに、宇宙飛行士がいました。ある日、"
if ten:
    text = "ある日、小さなロボットは新しいコンピューターを組み立てました。"
frame = prompt_frame(text,ten,hundred)
assert (ten and not hundred) or len(frame)>64
if hundred:
    assert any(int(frame[i:i+4],16)>=4096 for i in range(1,len(frame)-1,4))
Path("build/merged/frame.h" if merged else "build/hundred/frame.h" if hundred else "build/ten/frame.h" if ten else "build/wm/frame.h" if wm else "build/ja/frame.h" if ja else "build/frame.h").write_text("static const char frame[] = " +
                                json.dumps(frame.decode()) + ";")

# Check the Mac client's negotiation and output framing over a pseudo-terminal.
import os
import pty
import subprocess
import select

master, slave = pty.openpty()


def read_exact(size):
    data = b""
    while len(data) < size:
        assert select.select([master], [], [], 5)[0], "client timeout"
        data += os.read(master, size - len(data))
    return data


client = subprocess.Popen([sys.executable, "mac.py", "--port", os.ttyname(slave), text],
                          stdout=subprocess.PIPE)
try:
    assert read_exact(1) == b"!"
    ready = b"Pi-LLM ready prompt-v2 ja-wm100 stats-v1" if hundred else b"Pi-LLM ready prompt-v1" + (b" ja-wm10 stats-v1" if ten else b" ja-wm" if wm else b" ja-1M" if ja else b"")
    if merged: ready = ready.replace(b"wm100",b"wm45")
    os.write(master, ready + b"\r\n")
    assert read_exact(len(frame)) == frame
    response = b"pi-llm / stories260K\r\n[done] in text\r\n[done]\r\n"
    if ja:
        model = "ja-wm45" if merged else "ja-wm100" if hundred else "ja-wm10" if ten else "ja-wm" if wm else "ja-1M"
        response = f"pi-llm / {model}\r\n{text}\r\n[done]\r\n".encode()
    os.write(master, response)
    assert client.communicate(timeout=5)[0] == response
    assert client.returncode == 0
finally:
    if client.poll() is None:
        client.kill()
        client.wait()
    os.close(master)
    os.close(slave)

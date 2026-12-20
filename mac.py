"""Read or restart the Pi-LLM demo over macOS USB CDC ACM."""
import argparse
import os
import plistlib
import select
import subprocess
import sys
import termios
import time
import tty

from tokenize_story import encode
from ja.codec import VOCAB, encode as encode_ja


def ports(nodes, matched=False):
    for node in nodes:
        if "idVendor" in node and "USB Serial Number" in node:
            matched_here = (node.get("idVendor"), node.get("idProduct"),
                            node.get("USB Serial Number")) == (0xcafe, 0x4011, "PILLM1")
        else:
            matched_here = matched
        if matched_here and node.get("IOCalloutDevice", "").startswith("/dev/cu.usbmodem"):
            yield node["IOCalloutDevice"]
        yield from ports(node.get("IORegistryEntryChildren", []), matched_here)


def find_port():
    tree = subprocess.check_output(["ioreg", "-a", "-l", "-r", "-n", "Pi-LLM"])
    found = sorted(set(ports(plistlib.loads(tree)))) if tree.strip() else []
    if len(found) != 1:
        sys.exit("Pi-LLM を特定できません。USB データ端子とケーブルを確認し、"
                 "必要なら --port /dev/cu.usbmodem… を指定してください。")
    return found[0]


def prompt_frame(text, ten=False, hundred=False):
    if not text.strip():
        raise ValueError("書き出しを入力してください。既定の生成には引数を省略します。")
    if hundred:
        from ja.hundred_codec import encode as encode_hundred
        return b":" + b"".join(b"%04x" % token for token in encode_hundred(text)) + b"\n"
    if ten:
        from ja.ten_codec import encode as encode_ten
        tokens = encode_ten(text)
    else:
        tokens = encode(text) if text.isascii() else encode_ja(text, wm=True)
    return b":" + b"".join(b"%03x" % token for token in tokens) + b"\n"


def write_all(fd, data):
    while data:
        if not select.select([], [fd], [], 5)[1]:
            sys.exit("USB write timed out")
        n = os.write(fd, data)
        if not n:
            sys.exit("USB disconnected")
        data = data[n:]


def run(port, command, prompt=None, kin=False):
    fd = os.open(port, os.O_RDWR | os.O_NOCTTY | os.O_NONBLOCK)
    old = termios.tcgetattr(fd)
    try:
        tty.setraw(fd)
        settings = termios.tcgetattr(fd)
        settings[4] = settings[5] = termios.B115200
        termios.tcsetattr(fd, termios.TCSAFLUSH, settings)
        if prompt is not None or kin:
            write_all(fd, b"!")
            response = b""
            deadline = time.monotonic() + 8
            while b"\n" not in response and time.monotonic() < deadline:
                if select.select([fd], [], [], 1)[0]:
                    chunk = os.read(fd, 4096)
                    if not chunk:
                        sys.exit("USB disconnected")
                    response += chunk
            if kin and b"Pi-LLM ready kin-v1 ja-wm4k " not in response:
                sys.exit("Pi が4K関係モデルで応答しません。接続を確認してください。")
        if prompt is not None:
            if b"Pi-LLM ready kin-v1 " in response:
                sys.exit("4K関係モデルには python3 kin_usb.py --help を使ってください。")
            hundred = any(b"Pi-LLM ready prompt-v2 " + name + b" " in response
                          for name in (b"ja-wm100", b"ja-wm45"))
            if not hundred and b"Pi-LLM ready prompt-v1" not in response:
                sys.exit("プロンプト対応版の応答がありません。Pi の接続と kernel.img を確認してください。")
            legacy = b" ja-1M" in response
            japanese = not prompt.isascii()
            command = prompt_frame(prompt, ten=b" ja-wm10 " in response, hundred=hundred)
            if japanese != (legacy or b" ja-wm" in response):
                sys.exit("接続中のPiと入力言語が一致しません。日本語版には日本語、英語版には英語を入力してください。")
            if legacy and any(int(command[i:i+3],16) >= len(VOCAB)+3
                              for i in range(1,len(command)-1,3)):
                sys.exit("この書き出しには日本語 WhiteMatter 版が必要です。")
        write_all(fd, command)
        pending = b""
        ping = command == b"!"
        header = b"Pi-LLM ready" if ping else b"pi-llm / "
        started = False
        deadline = time.monotonic() + 60
        while time.monotonic() < deadline:
            if not select.select([fd], [], [], 1)[0]:
                continue
            chunk = os.read(fd, 4096)
            if not chunk:
                sys.exit("USB disconnected")
            deadline = time.monotonic() + 60
            pending += chunk
            if not started:
                if header not in pending:
                    pending = pending[-len(header):]
                    continue
                started = True
                pending = pending[pending.index(header):]
                chunk = pending
            sys.stdout.buffer.write(chunk)
            sys.stdout.buffer.flush()
            if (ping and b"\n" in pending) or b"\r\n[done]\r\n" in pending:
                return
            pending = pending[-12:]
        sys.exit("Pi-LLM response timed out")
    finally:
        termios.tcsetattr(fd, termios.TCSANOW, old)
        os.close(fd)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--replay", action="store_true")
    mode.add_argument("--bench", action="store_true", help="ARM 比較計測（bench-v1 専用）")
    mode.add_argument("--ping", action="store_true")
    mode.add_argument("prompt", nargs="?", help="10M版・45M版・100M版は最大80トークン、旧日本語版は最大80文字、英語版は最大127トークン")
    args = parser.parse_args()
    command = b"B" if args.bench else b"!" if args.ping else b"?" if args.replay else b"r"
    if args.prompt is not None and not args.prompt.strip():
        parser.error("書き出しが空です。")
    try:
        run(args.port or find_port(), command, args.prompt)
    except (OSError, ValueError) as exc:
        parser.error(str(exc))

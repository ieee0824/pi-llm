"""Single fixed transfer from the Mac over the isolated NUC Ethernet cable."""
import argparse
import hashlib
import os
from pathlib import Path
import re
import socket

ADDRESS = ("10.0.2.100", 24042)
PEER = "10.0.2.15"
HELLO = ("PILLM-GPU/1 NUC", "PILLM-GPU/2 NUC")
MODEL = "b8d9a64357de5a2f39d398cad24d84077a937b0061f1f963c0cc0bde12af07b7"
LENGTH = 1929527360
SAMPLES = [
    ("dev", "9612f909184255e3659b67768c11c340984f7f4e89705d86afdf6dab38157a5c"),
    ("reserve", "ba3d0242d7c4dc483b7fcfb57bd7cd614858ca087587f5b3816f8b175d2a3c18"),
]


def fixtures(work):
    parts = []
    for name, sha in SAMPLES:
        b = (work / (name + ".bin")).read_bytes()
        if len(b) != 32840 or hashlib.sha256(b).hexdigest() != sha:
            raise ValueError("wrong " + name)
        parts.append(b)
    return b"".join(parts)


def check_model(file):
    file.seek(0)
    if (os.fstat(file.fileno()).st_size != LENGTH or
            hashlib.file_digest(file, "sha256").hexdigest() != MODEL):
        raise ValueError("unexpected QW41 3B image")
    file.seek(0)


def probe_complete(lines):
    if not lines or lines[0] not in HELLO:
        return False
    if len(lines) != 18 or lines[1:3] != [
        "FIXTURES_OK bytes=65680", "PCI 0000:00:02.0 8086:9a78 i915 renderD128"
    ]:
        return False
    devices = [line for line in lines if line.startswith("GPU ")]
    if len(devices) != 1 or lines[3] != devices[0] or not re.fullmatch(
            r'GPU name="[^"]+" vendor=0x8086 type=0x4 fp=0x[0-9a-f]+ driver="[^"]+"', devices[0]):
        return False
    if not int(devices[0].split(" fp=")[1].split()[0],16) & 4:
        return False
    expected = [(n, offset, count, n*count) for n in range(1, 5)
                for offset, count in [(0, 160), (7, 141), (159, 1)]]
    seen = []
    for s in lines:
        if s.startswith(("STOP", "FIRST_MISMATCH", "ERROR", "OFFLOAD_ERROR", "INVALID_REPLY")):
            return False
        if s.startswith("PROBE "):
            match = re.fullmatch(r"PROBE width=(\d+) first=(\d+) rows=(\d+) checked=(\d+) gpu_ns=[1-9]\d*", s)
            if not match:
                return False
            seen.append(tuple(map(int, match.groups())))
    return seen == expected and lines[-2:] == [
        "PROBE_OK launches=12 checked=3020 rejected=5", f"SEND_MODEL bytes={LENGTH}"]


def serve(conn, log, sample_data, image):
    if conn.getpeername()[0] != PEER:
        raise ValueError("unexpected cable peer")
    conn.settimeout(180)
    sent = False
    lines = []
    with conn.makefile("rb") as src:
        for i in range(1024):
            raw = src.readline(4097)
            if not raw or len(raw)>4096 or raw[-1:] != b"\n" or not raw[:-1].isascii():
                raise ValueError("invalid or missing reply")
            line = raw[:-1].decode("ascii")
            if not line.isprintable():
                raise ValueError("control character")
            log.write(raw)
            log.flush()
            lines.append(line)
            if not line.startswith(("PROBE ", "MICRO ", "RANGE ")):
                print(line,flush=True)
            if i==0:
                if line not in HELLO:
                    raise ValueError("wrong protocol")
                conn.sendall(sample_data)
            elif line.startswith("SEND_MODEL"):
                if sent or not probe_complete(lines):
                    raise ValueError("GPU did not pass the required checks")
                sent = True
                # No operation requested by the peer can change the file or size.
                remaining = LENGTH
                while remaining:
                    block = image.read(min(remaining, 1 << 20))
                    if not block:
                        raise ValueError("short read")
                    conn.sendall(block)
                    remaining -= len(block)
            elif line.startswith(("STOP", "FIRST_MISMATCH", "INVALID_REPLY", "OFFLOAD_ERROR")):
                raise ValueError(line)
            elif line == "LAB_OK":
                if not sent or f"MODEL_OK bytes={LENGTH} sha256={MODEL}" not in lines:
                    raise ValueError("missing model confirmation")
                if (lines.count("PRIMARY_OK")!=1 or
                        sum(s=="DOT_OK" or s.startswith("DOT_UNAVAILABLE build:") for s in lines)!=1):
                    raise ValueError("incomplete benchmark")
                if "ALGORITHM gate16" in lines or lines[0]==HELLO[1]:
                    gates = sum(s=="PREFILL_OK" or s.startswith("GATES_UNAVAILABLE build:") for s in lines)
                    if lines.count("ALGORITHM gate16")!=1 or gates!=1:
                        raise ValueError("incomplete prefill benchmark")
                if lines[0]==HELLO[1]:
                    both = "DOT_OK" in lines and "PREFILL_OK" in lines
                    if lines[-2]!=("JOINT_OK" if both else "JOINT_UNAVAILABLE"):
                        raise ValueError("incomplete joint benchmark")
                    if sum(s.startswith("JOINT ") for s in lines)!=(40 if both else 0):
                        raise ValueError("joint row count")
                return
    raise ValueError("too many status lines")


def listen(work, model, target):
    payload = fixtures(work)
    with model.open("rb") as file, socket.socket() as server:
        check_model(file)
        server.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        server.bind(ADDRESS)
        server.listen(1)
        server.settimeout(1200)
        with target.open("xb") as log:
            print("Waiting on", ADDRESS, "for", PEER, flush=True)
            conn, _ = server.accept()
            with conn:
                serve(conn,log,payload,file)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("work",type=Path)
    p.add_argument("model",type=Path)
    p.add_argument("log",type=Path)
    args = p.parse_args()
    listen(args.work,args.model,args.log)

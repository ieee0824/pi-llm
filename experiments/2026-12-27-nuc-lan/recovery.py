"""Negative tests only, after loading the two documented models on a direct cable."""
import socket
import time
import zlib

SIZE = 278139456
CHUNK = bytes(4 << 20)
ORIGINAL = "MODEL QW41 309012032 be34a60c tile"
SMALL = "MODEL QW4B 278139456 0d780b0f tile"
start = time.monotonic()


def check(reader, want):
    line = reader.readline(2048)
    if line != (want + "\n").encode():
        raise ValueError((line[:100], want))
    if not line.startswith(b"RECEIVED"):
        print(f"{time.monotonic() - start:.6f}", want, flush=True)


def command(conn, reader, request, want):
    conn.sendall((request + "\n").encode())
    check(reader, want)


def blocks():
    for i in range(0, SIZE, len(CHUNK)):
        yield CHUNK[:SIZE - i]


def test(listener, broken):
    conn, addr = listener.accept()
    with conn, conn.makefile("rb") as reader:
        if addr[0] != "10.0.2.15":
            raise ValueError("unexpected peer")
        conn.settimeout(70)
        check(reader, "READY pillm-nuc/1")
        for request, want in [("PING", "PONG"), ("CAPS", "RAM 1"), ("STATUS", ORIGINAL),
                              ("LOAD 1 00000000", "ERROR length")]:
            command(conn, reader, request, want)
        if broken:
            command(conn, reader, f"LOAD {SIZE} 00000000", f"SEND {SIZE} 00000000")
            conn.sendall(CHUNK[:32768])
            print("disconnect after 32768 bytes", flush=True)
            return
        crc = 0
        for block in blocks():
            crc = zlib.crc32(block, crc)
        for expected, error in [(crc ^ 1, "crc"), (crc, "header")]:
            desc = f"{SIZE} {expected:08x}"
            command(conn, reader, "LOAD " + desc, "SEND " + desc)
            sent = 0
            for block in blocks():
                conn.sendall(block)
                sent += len(block)
                check(reader, f"RECEIVED {sent}")
            check(reader, "ERROR " + error)
            for request, want in [("STATUS", ORIGINAL), ("SWAP", SMALL), ("SWAP", ORIGINAL)]:
                command(conn, reader, request, want)
        command(conn, reader, "DETACH", "DETACHED")


if __name__ == "__main__":
    with socket.create_server(("10.0.2.100", 24041), backlog=1) as server:
        server.settimeout(120)
        test(server, True)
        test(server, False)

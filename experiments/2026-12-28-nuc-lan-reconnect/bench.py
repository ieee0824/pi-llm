"""Only connect to the dedicated RAM app. No uploads, inference, or GPU jobs."""
from pathlib import Path
import argparse
import socket
import time
import csv

KERNEL = b"pi-block-guide-avx2-pool4"
MODEL = b"MODEL QW41 1929527360 1ef377ed "+KERNEL
PORT = b"PORT zswap"


def session(conn, reset):
    conn.settimeout(40)
    with conn.makefile("rb") as f:
        def exchange(cmd, answer):
            if cmd:
                conn.sendall(cmd+b"\n")
            reply = f.readline(128)
            if reply != answer+b"\n":
                raise ValueError(f"unexpected reply to {cmd!r}: {reply!r}")

        exchange(None, b"READY pillm-nuc/1")
        exchange(b"PING", b"PONG")
        exchange(b"CAPS", b"RAM 1")
        exchange(b"STATUS", MODEL)
        start = time.perf_counter_ns()
        if reset:
            request = b"KERNEL "+KERNEL
            exchange(request, request)
        port = time.perf_counter_ns()
        exchange(PORT, PORT)
        end = time.perf_counter_ns()
        exchange(b"STATUS", MODEL)
        exchange(b"DETACH", b"DETACHED")
        return port-start, end-port, end-start


def run(path):
    with socket.socket() as s, path.open("x") as f:
        w = csv.writer(f, lineterminator="\n")
        w.writerow(["run", "condition", "kernel_ns", "port_ns", "total_ns"])
        s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        s.bind(("10.0.2.100", 24041))
        s.listen(1)
        s.settimeout(50)
        for i, condition in enumerate("ABBABAAB", 1):
            conn, addr = s.accept()
            with conn:
                if addr[0] != "10.0.2.15":
                    raise ValueError("unrecognized peer")
                times = session(conn, condition == "A")
            w.writerow([i, condition, *times])
            f.flush()
            print(i, condition, times, flush=True)


if __name__ == "__main__":
    args = argparse.ArgumentParser(description=__doc__)
    args.add_argument("csv", type=Path)
    run(args.parse_args().csv)

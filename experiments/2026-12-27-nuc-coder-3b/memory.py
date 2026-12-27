"""Retained allocations computed from UEFI type sizes; not a machine-wide peak."""
from pathlib import Path
import re
import sys


def report(folder):
    sizes = dict((name, int(n)) for name, n in re.findall(
        r"print-type-size type: `([^`]+)`: (\d+) bytes", (folder/"uefi-sizes.txt").read_text()))
    def panels(n):
        return 2 * ((n+4095)//4096)*4096
    unit = 2**30
    one = panels(965310528)
    three = panels(1929527360)
    session = sizes["Engine"] + sizes["trio::Guide"]
    n3, n1 = sizes["coder3::net::Network"], sizes["large::net::Network"]
    # A network includes all layer caches and the per-layer scratch arrays.
    assert n3 > sizes["coder3::net::Cache"]*36 == 144 * 2**20
    assert n1 > sizes["large::net::Cache"]*28 == 112 * 2**20
    for name, n in [
        ("3B + panels, detached", three),
        ("3B + panels, guide and inference", three+session+n3),
        ("3B + 1.5B with both panels, detached", three+one),
        ("both, 3B active after reconnect", three+one+session+n3),
        ("both used in one session", three+one+session+n1+n3),
    ]:
        print(f"{name:38s} {n:11d} bytes {n/unit:.4f} GiB {n/(64*unit):.2%} of 64 GiB")


if __name__ == "__main__":
    report(Path(sys.argv[1]) if len(sys.argv)>1 else Path(__file__).resolve().parent)

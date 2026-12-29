"""Reduce the two offline verification logs without retaining model data."""
import argparse
import hashlib
from pathlib import Path
import re
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2026-12-28-nuc-igpu-uefi"))
import vocab
from vocab import check


def trace():
    raw = vocab.TRACE.read_bytes()
    check(hashlib.sha256(raw).hexdigest() == vocab.TRACE_SHA, "CPU trace hash")
    task, pos = 0, 0
    for line in raw.decode().splitlines():
        fields = line.removeprefix("> ").split()
        if not fields:
            continue
        if fields[0] == "INPUT":
            task += 1
            pos = 0
        if fields[0] == "TOKEN":
            yield task, pos, fields[1:5]
            pos += 1


def summarize(cpu, eu):
    check("test result: ok. 1 passed; 0 failed;" in cpu, "incomplete CPU run")
    header = cpu.splitlines()[0]
    check(header == "corpus distinct=719 5907304 "
          "b4d06ffc0d307a22d5c9defea1bdb3bbb9cb84b7d76f91d597961646c53e20c9",
          "unexpected activation records")
    rows = re.findall(r"set=(\d+) pos=(\d+) key=(\d+)/(\d+) crc=([0-9a-f]{8}) "
                      r"top=(\d+) second=(\d+) bits=([0-9a-f]{8}),([0-9a-f]{8})", cpu)
    check(len(rows) == 719, "missing reference scores")
    counts = [0]*8
    digest = hashlib.sha256()
    for i, (record, reference) in enumerate(zip(rows, trace(), strict=True)):
        task, pos, expected = reference
        check(tuple(map(int, record[:4])) == (*divmod(i, 4), task, pos), "wrong order")
        check(list(record[5:]) == expected, "top two or score bits")
        counts[task-1] += 1
        digest.update(bytes.fromhex(record[4]))
    print(header)
    print(f"cpu top2=719 keys={counts} score_crcs_sha256={digest.hexdigest()}")
    totals = [0]*4
    actual = iter(eu.splitlines())
    for group in range(180):
        n = 4 if group < 179 else 3
        for width in range(1, n+1):
            num = n if width == 1 else width
            totals[width-1] += num
            label = "stripe" if width == 1 else f"n={width} shared=1"
            msg = f"set={group} {label} rows={num*vocab.ROWS} bits=ok "
            if width == 1:
                msg += "layout=ok "
            msg += "loads=ok stores=ok clamp=" + ("skip" if n == 3 and width == 1 else "ok")
            check(next(actual, None) == msg, f"missing check at set {group} {label}")
    check(next(actual, None) is None, "unexpected trailing checks")
    for name, positions in zip(("stripe", "batch2", "batch3", "batch4"), totals, strict=True):
        print(f"{name} positions={positions} scores={positions*vocab.ROWS} "
              "all_bits=ok all_addresses=ok")
    print(f"compared_scores={sum(totals)*vocab.ROWS} distinct_positions={len(rows)} "
          f"eu_log_sha256={hashlib.sha256(eu.encode()).hexdigest()}")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("cpu", type=Path)
    p.add_argument("eu", type=Path)
    args = p.parse_args()
    summarize(args.cpu.read_text(), args.eu.read_text())

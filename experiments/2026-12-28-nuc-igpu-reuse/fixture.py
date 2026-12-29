"""Build small, local records from the pinned CPU trace. No GPU access."""
import argparse
import hashlib
from pathlib import Path
import struct
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2026-12-28-nuc-igpu-uefi"))
import vocab
import tile

def four(task, first):
    return tuple((task, first+j) for j in range(4))

DEV = (vocab.KEYS, four(3, 8))
RESERVE = (four(6, 12), four(8, 24))


def prepare(out, reserve, *, additional=(), corpus=False):
    def verify(path, sha):
        with path.open("rb") as f:
            if hashlib.file_digest(f, "sha256").hexdigest() != sha:
                raise ValueError("unexpected file " + path.name)

    for path, sha in ((tile.MODEL, tile.MODEL_SHA), (tile.HIDDEN, tile.HIDDEN_SHA),
                      (vocab.TRACE, vocab.TRACE_SHA)):
        verify(path, sha)
    trace = {}
    task = 0
    for line in vocab.TRACE.read_text().splitlines():
        w = line.removeprefix("> ").split()
        if not w:
            continue
        if w[0] == "INPUT":
            task += 1
            pos = 0
        if w[0] == "TOKEN":
            trace[task, pos] = struct.pack("<6I", task, pos, int(w[1]), int(w[2]),
                                           int(w[3], 16), int(w[4], 16))
            pos += 1
    chosen = [key for group in DEV+RESERVE+additional for key in group]
    if corpus:
        if task != 8 or len(trace) != 719:
            raise ValueError("unexpected corpus")
        chosen = sorted(trace)
    if len(set(chosen)) != len(chosen):
        raise ValueError("overlapping IDs")
    records = {}
    with tile.HIDDEN.open("rb") as f:
        for record in iter(lambda: f.read(8200), b""):
            if len(record) != 8200:
                raise ValueError("truncated hidden state")
            key = struct.unpack_from("<II", record)
            if key in chosen:
                if key in records:
                    raise ValueError("duplicate record key")
                records[key] = record[8:]
    if len(set(records.values())) != len(chosen):
        raise ValueError("missing or duplicate activation")
    selected = (additional or RESERVE) if reserve else DEV
    if corpus:
        selected = (chosen,)
    data = b"".join(trace[key]+records[key] for group in selected for key in group)
    with out.open("xb") as f:
        f.write(data)
    print("corpus" if corpus else "reserve" if reserve else "dev", f"distinct={len(chosen)}", len(data),
          hashlib.sha256(data).hexdigest())


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("out", type=Path)
    p.add_argument("--reserve", action="store_true")
    args = p.parse_args()
    prepare(args.out, args.reserve)

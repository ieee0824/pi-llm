"""Losslessly reconstruct the LAN log, including progress and detach.

The archive only stores observation records, five clock counts and digests.
During capture require byte equality to the independent line-by-line log.
"""
from hashlib import sha256
from itertools import groupby
import json
from pathlib import Path
from statistics import median
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from four_board import KERNEL, MODEL, PROFILE, RESIDENT, require
from four_run import REPLIES, STATE, keyframe, numbers, parse_report, prompts


def answer(d, text, limit):
    yield "> " + keyframe(text, limit)
    inp, *tokens, done = d["wire"]
    yield inp
    yield d["prefix"]
    past, = numbers(d["prefix"], "PREFIX", 1)
    inputs = len(inp.split()) - 1
    for i, t in enumerate(tokens):
        while past < inputs+i:
            past = min(past+16, inputs+i)
            for layer in (6, 12, 18, 24):
                yield f"PROGRESS {past} {layer}"
        yield t
    yield done
    for stat, data in zip(REPLIES, d["replies"], strict=True):
        yield "> " + stat
        yield data


def reconstruct(label, raw, clock):
    yield from ("READY pillm-nuc/1", "> PING", "PONG", "> CAPS", "RAM 1",
                "> IGPU SESSION", RESIDENT, "> STATUS", f"MODEL {MODEL} {KERNEL}",
                "> REUSE", "REUSE 1")
    for name in PROFILE:
        yield "> " + name
        yield name
    yield from ("> VSTATE", STATE, "> CLOCK", clock)
    hz = median(numbers(clock, "CLOCK", 5))*50
    require(2.95e9 < hz < 3.05e9, "TSC samples")
    grid = label == "grid24"
    qs, limit, _ = prompts(raw[0]["stage"])
    serial = raw[0]["serial"]
    for _, block in groupby(enumerate(raw), key=lambda item: item[0] if grid else
                            (item[1]["trial"], item[1]["mode"])):
        block = list(block)
        first = block[0][1]
        mode = first["mode"]
        groups = first.get("division", 1187)
        arg = f" {groups}" if grid or groups != 1187 else ""
        yield f"> FOUR {mode.upper()}{arg}"
        yield f"FOUR {mode} serial={serial}"
        for _, d in block:
            require(d["serial"] == serial and d["hz"] == hz, "clock or serial")
            yield from answer(d, qs[d["task"]-1][1], limit)
            f = parse_report(d["replies"][-1], mode)
            require(f["serial"] == serial + f["calls"], "nonconsecutive GPU sequence")
            serial = f["serial"]
        if label == "check23":
            return  # first development pass stopped in the host row-count check
        yield from ("> VSTATE", STATE)
    yield from ("> FOUR CPU", f"FOUR cpu serial={serial}")
    if not grid:
        yield from ("> IGPU SESSION", RESIDENT)
    yield from ("> IGPU DETACH", "DETACHED")


def verify_transcript(root, original=None):
    path = root / "observations.jsonl"
    data = path.read_bytes()
    raw = list(map(json.loads, data.splitlines()))
    meta = root / "control.json"
    if original:
        wire = (original / "wire.log").read_bytes()
        clock, = (s for s in wire.decode("ascii").splitlines() if s.startswith("CLOCK "))
    else:
        saved = json.loads(meta.read_bytes())
        clock = saved["clock"]
    rebuilt = "".join(line+"\n" for line in reconstruct(root.name, raw, clock)).encode("ascii")
    check = dict(clock=clock, bytes=len(rebuilt), wire_sha256=sha256(rebuilt).hexdigest(),
                 observations_sha256=sha256(data).hexdigest())
    if original:
        require(rebuilt == wire, f"{root.name}: wire replay failed")
        with meta.open("x") as f:
            print(json.dumps(check, indent=2), file=f)
    else:
        require(check == saved, f"{root.name}: transcript hash")
    return raw


if __name__ == "__main__":
    import argparse
    import shutil
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("original", type=Path)
    p.add_argument("archive", type=Path)
    p.add_argument("labels", nargs="+")
    args = p.parse_args()
    for name in args.labels:
        live, archived = args.original / name, args.archive / name
        archived.mkdir(exist_ok=False, parents=True)
        shutil.copyfile(live/"observations.jsonl", archived/"observations.jsonl")
        captured = verify_transcript(archived, live)
        require(verify_transcript(archived) == captured, "replay")
        print(name, len(captured), "answers, byte-exact wire replay")

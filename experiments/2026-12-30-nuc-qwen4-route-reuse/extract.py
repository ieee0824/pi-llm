"""Verified host replay of already measured prompts. No network or target access."""
import argparse
import hashlib
import json
import math
import os
from pathlib import Path
import struct
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
STUDIES = HERE.parent
sys.path.insert(0, str(STUDIES / "2026-12-30-nuc-qwen4-q8"))
from q8study import CACHE, DISK, VOCAB, check_answer, match, read_rows, require
from channel import top_two

EXPLORATORY = {
    "twice": "q8/results/kernel",
    "circle": "q8/results/confirm",
    "first_item": "q8/results/confirm",
    "cities": "joint/results/confirm",
    "tail_item": "joint/results/confirm",
    "intervals": "serving/results/intervals",
}
HELD = dict.fromkeys(("boxes", "midpoint"), "block4/results/confirm")
N_LAYERS, USED = 40, 8
LABELS = ("ffn_moe_topk", "ffn_moe_weights_norm")


def control(case):
    path = (EXPLORATORY | HELD)[case]
    root = STUDIES / ("2026-12-30-nuc-qwen4-" + path)
    if case in HELD:
        # No reuse for k's selection. Open confirmation only after full replay.
        sys.path.insert(0, str(root.parent.parent))
        import blocks
        blocks.run(root.parent, "confirm")
    rows = [r for r in read_rows(root) if r["case"] == case and r["audit"]]
    require(len(rows) >= 2, "missing audit controls")
    for r in rows:
        check_answer(r)
        match(r, rows[0])
    return rows[0]


def parse_trace(trace, count):
    # A record stores the lossless integer IDs (0..255) and the unmodified
    # probabilities. Header and duplicate float encoding are reconstructed.
    out = []
    for pos in range(count):
        buf = bytearray()
        for layer in range(N_LAYERS):
            for name in LABELS:
                require(trace.readline(128) == f"{pos} {name}-{layer} 8\n".encode(), "route order")
                data = trace.read(4*USED)
                require(len(data) == 4*USED, "short event")
                if name == LABELS[0]:
                    ids = bytes(int(v) for v in struct.unpack("<8f", data))
                    require(struct.pack("<8f", *ids) == data, "fractional ID")
                    buf.extend(ids)
                else:
                    buf.extend(data)
        out.append(buf.hex())
    require(not trace.read(1), "trailing trace")
    return out


def verify(payload, row):
    require(payload["case"] == row["case"] and payload["logits"] == row["stats"]["logits"]
            and payload["routes"] == row["stats"]["routes"], "wrong control")
    count = len(row["input"]) + len(row["tokens"]) - 1
    require(len(payload["events"]) == count, "incomplete trace")
    trace, digest = [], hashlib.sha256()
    for event in payload["events"]:
        line = bytes.fromhex(event)
        require(len(line) == N_LAYERS * 5 * USED, "bad event width")
        layers = []
        for i, start in enumerate(range(0, len(line), 5*USED)):
            ids = line[start:start+USED]
            raw = line[start+USED:start+5*USED]
            probs = struct.unpack("<8f", raw)
            require(len(set(ids)) == USED and all(0 <= x <= 1 for x in probs)
                    and math.isclose(sum(probs), 1, abs_tol=1e-5)
                    and list(probs) == sorted(probs, reverse=True), "invalid top eight")
            digest.update(bytes([i]) + struct.pack("<8f", *ids) + bytes([i]) + raw)
            layers.append(tuple(ids))
        trace.append(tuple(layers))
    require(digest.hexdigest() == payload["routes"], "route hash mismatch")
    return trace


def capture(binary, path, row):
    require(DISK.is_mount() and CACHE.stat().st_dev == DISK.stat().st_dev, "external Cache missing")
    require(not path.exists(), "record already exists")
    env = dict(os.environ, Q4_CACHE=str(CACHE), Q4_TRACE_ROUTES="1", Q4_ALL_SCORES="1")
    env.pop("Q4_TRACE_POS", None)
    request = " ".join(map(str, row["input"])) + "\n"
    with tempfile.TemporaryDirectory(dir=path.parent) as d:
        trace, scores = Path(d) / "routes.bin", Path(d) / "scores.f32"
        result = subprocess.run([binary.resolve(), str(row["limit"]), scores, trace],
                                input=request, env=env, text=True, capture_output=True, timeout=1800)
        require(result.returncode == 0, f"host failed {result.returncode} {result.stderr[-260:]}")
        count = len(row["input"]) + len(row["tokens"]) - 1
        lines = result.stdout.splitlines()
        digest = hashlib.sha256()
        with scores.open("rb") as f:
            for i, (line, pred) in enumerate(zip(lines, row["tokens"], strict=True)):
                require(line == f'TOKEN {len(row["input"])-1+i} ' + " ".join(map(str, pred)),
                        "prediction or stop mismatch")
                values = f.read(VOCAB * 4)
                require(len(values) == VOCAB * 4 and list(top_two(values)) == pred, "score file")
                if not i:
                    require(hashlib.sha256(values).hexdigest() == row["sha256"], "first row")
                digest.update(values)
            require(not f.read(1), "trailing scores")
        with trace.open("rb") as f:
            events = parse_trace(f, count)
    data = dict(case=row["case"], routes=row["stats"]["routes"], logits=digest.hexdigest(),
                events=events)
    verify(data, row)
    with path.open("x") as out:
        print(json.dumps(data, indent=2), file=out)


def load(root, case, binary=None):
    row = control(case)
    path = root / (case + ".json")
    if binary is not None:
        capture(binary, path, row)
    events = verify(json.loads(path.read_text()), row)
    n = len(row["input"])
    return events[16:n-1], events[n:]


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root", type=Path)
    p.add_argument("cases", nargs="+", choices=tuple(EXPLORATORY) + tuple(HELD))
    p.add_argument("--host", type=Path, help="create a new record on the Mac, once")
    args = p.parse_args()
    for name in args.cases:
        print("checking", name, flush=True)
        prompt, tail = load(args.root, name, args.host)
        print("verified", name, len(prompt), len(tail), flush=True)

"""Compare all logits to the pinned, unmodified Mac CPU reference."""
import hashlib
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-29-nuc-qwen4-smp"))
import bench
import terminal
from channel import client, COUNT
from layout import require

PLAN = "nt-ar-bc-du16-tvfast"
ROW = 248320 * 4


def cases(root):
    short = root / "q8/joint/serving/diagnose"
    edge = root / "long4096/ref-edge"
    held = root / "parity/held"
    yield "short", list(map(int, (short/"ids.txt").read_text().split())), 128, short/"mac.txt", short/"all.f32"
    yield "edge", json.loads((edge/"result.json").read_text())["input"], 1, edge/"tokens.txt", edge/"first.f32"
    yield "held", list(map(int, (held/"ids").read_text().split())), 4, held/"tokens", held/"all.f32"


def reference(case):
    name, ids, limit, tokens, raw = case
    expected = []
    for line in tokens.read_text().splitlines():
        tag, pos, a, b, x, y = line.split()
        require(tag == "TOKEN" and int(pos) == len(ids)-1+len(expected), "position")
        expected.append([int(a), int(b), x, y])
    require(len(expected) == limit and raw.stat().st_size == ROW*limit, name)
    with raw.open("rb") as f:
        first = f.read(ROW)
        digest = hashlib.sha256(first)
        while chunk := f.read(ROW):
            digest.update(chunk)
    return name, ids, limit, expected, first, digest.hexdigest()


def run(root, out):
    plan = [reference(case) for case in cases(root)]
    out.mkdir()
    results = {}
    with (out/"wire.log").open("x") as log, client(timeout=120, log=log) as q:
        n, state, wide = q.hello()
        require(n == COUNT and wide and q.limits() == (4096, 1024), "guest")
        terminal.configure(q, q8=PLAN, prefill="mix4")
        terminal.header_state(q, "ON")
        hz = bench.clock(q)
        try:
            for name, ids, limit, expected, first, digest in plan:
                print(name, len(ids), limit, flush=True)
                r, data = bench.measure(q, (name, PLAN, 4, True, 0), (ids, limit), hz, prefill="mix4")
                (out/(name+".json")).write_text(json.dumps(r)+"\n")
                (out/(name+".f32")).write_bytes(data)
                result = dict(inputs=len(ids), predictions=len(r["tokens"]),
                              first_equal=data == first, top_two_equal=r["tokens"] == expected,
                              mac=digest, nuc=r["stats"]["logits"])
                results[name] = result
                print(result, flush=True)
                (out/"results.json").write_text(json.dumps(results, indent=2)+"\n")
        finally:
            terminal.configure(q)
            terminal.prompt_groups(q, "mix4")
            q.state(state)
    require(all(r["mac"] == r["nuc"] and r["first_equal"] and r["top_two_equal"]
                for r in results.values()), "score mismatch")


if __name__ == "__main__":
    run(Path(sys.argv[1]), Path(sys.argv[2]))

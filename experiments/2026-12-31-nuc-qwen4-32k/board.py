"""Check the final evaluated position and compare the short regression."""
import hashlib
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-29-nuc-qwen4-smp"))
import bench
import terminal
from channel import client, COUNT, valid_question
from layout import require

PLAN = "nt-ar-bc-du16-tvfast"
CTX = 32768


def prompt():
    def encode(n):
        return terminal.encode_question(
            "Ignore the padding:" + " oak"*n +
            "\nWrite a Python function triple(n) that returns three times n. Code only.", 1)
    ids = encode(CTX-1-len(encode(0)))
    require(len(ids) == CTX-1, "token count")
    valid_question(ids, 2)
    try:
        encode(CTX+1-len(encode(0)))
    except ValueError as exc:
        require(str(exc) == "question bounds", str(exc))
    else:
        raise ValueError("tokenizer accepted oversized input")
    return ids


def boundary():
    def encode(n):
        return terminal.encode_question("空白埋め用の単語列です。" + " lake"*n +
                                        "\n上の単語列を無視し、春の花を3つ挙げてください。", 1)
    ids = encode(8193 - len(encode(0)))
    require(len(ids) == 8193, "boundary token count")
    return ids


def run(out):
    ids = prompt()
    short = json.loads((out.parent.parent/"parity/compare/short.json").read_text())
    require(len(short["input"]) == 77 and short["limit"] == 128, "short case")
    out.mkdir()
    summary = {}
    with (out/"wire.log").open("x") as log, client(timeout=60, log=log) as q:
        n, state, wide = q.hello()
        require(n == COUNT and wide and q.limits() == (CTX, 1024), "guest")
        for bad in ("1025 0 0", "2 0" + " 248319"*CTX, "1 0" + " 1"*(CTX+1)):
            q.ask("Q4 ASK "+bad, "ERROR Q4 question")
        terminal.configure(q, q8=PLAN, prefill="mix4")
        terminal.header_state(q, "ON")
        hz = bench.clock(q)
        try:
            for name, data, limit in [("short", short["input"], 128),
                                      ("boundary", boundary(), 1), ("edge", ids, 2)]:
                print(name, len(data), limit, flush=True)
                r, _ = bench.measure(q, (name, PLAN, 4, True, 0), (data, limit), hz, prefill="mix4")
                (out/(name+".json")).write_text(json.dumps(r)+"\n")
                if name == "short":
                    bench.match(short, r)
                    require(r["stats"]["logits"] == "88f4d4df0a006624c89ccaf786afb9949308414c9f685fe8b1cb6c31cd5bbb4e",
                            "short logits")
                else:
                    require(len(r["tokens"]) == limit and terminal.header_state(q)[2] == 0, "context edge")
                summary[name] = dict(inputs=len(data), predictions=len(r["tokens"]),
                    input_sha256=hashlib.sha256(" ".join(map(str,data)).encode()).hexdigest(),
                    logits=r["stats"]["logits"], first_s=r["first_s"], memory=r["memory"],
                    total_s=r["total_s"], first=r["tokens"][0], last=r["tokens"][-1])
                (out/"results.json").write_text(json.dumps(summary, indent=2)+"\n")
                print(summary[name], flush=True)
        finally:
            failed = sys.exc_info()[0] is not None
            try:
                terminal.configure(q)
                terminal.prompt_groups(q, "mix4")
                q.state(state)
            except (EOFError, OSError, ValueError):
                if not failed:
                    raise
                print("Could not restore mode after failure", file=sys.stderr)


if __name__ == "__main__":
    if sys.argv[1:] == ["--offline"]:
        print(len(boundary()), len(prompt()))
    else:
        run(Path(sys.argv[1]))

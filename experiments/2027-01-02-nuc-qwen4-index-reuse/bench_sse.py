"""OpenCode's loopback adapter with its normal 0.5B draft, no external clients or tools."""
import argparse
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from bench_index import client, digest, fixtures, ready, require, save, terminal, warm
from bench_opencode import observe, oc, post


def seed():
    def prompt(n):
        return [dict(role="user", content="以下の目印は無視してください。" + n*" pear"
                     + "\n順番に3の倍数を10個、数字だけで答えてください。")]

    def length(messages):
        body = dict(model=oc.MODEL, messages=messages, stream=True, max_tokens=8)
        ids, limit = oc.encode_request(body, oc.LIMITS, False, fast=True)
        require(limit == 8, "unexpected output budget")
        return len(ids)

    messages = prompt(2044-length(prompt(0)))
    require(length(messages) == 2044, "initial prompt is not at the dense boundary")
    return messages


def run(messages, cases, out, new):
    require(not out.exists(), "result exists")
    with client(timeout=30) as q:
        ready(q)
        require(q.indexed_sessions() == new and terminal.input_plan(q) == (16, 127), "unexpected guest")
        public = q.guide_state()
    rows = []
    with TemporaryDirectory() as tmp, patch.dict(oc.os.environ):
        for name in ("NUC_DRAFT", "NUC_SESSION_CACHE"):
            oc.os.environ.pop(name, None)
        tracker = oc.session_cache.configured(Path(tmp), automatic=True)
        with oc.opencode_server(tracker, oc.opencode_draft.configured(), fast=True) as (server, key):
            require(server.draft and tracker.slots == 2 and tracker.guide, "automatic settings")
            for step in ("seed", "follow", "other"):
                row = dict(step=step)
                sid = "ses_boundaryOther" if step == "other" else "ses_boundaryFirst"
                observations = []
                with observe(observations):
                    answer = post(server, key, sid, messages, row)
                require(len(observations) == 1, "unmatched request")
                row.update(observations[0], answer=digest(answer))
                rows.append(row)
                print(step, row["inputs"], row["receipt"], row["skipped"],
                      "first SSE %.4fs" % row["first_http_s"], flush=True)
                save(out.with_suffix(".partial"), rows)
                if step == "seed":
                    messages = messages + [dict(role="assistant", content=answer),
                                           dict(role="user", content="今度は5の倍数を10個。")]
        require(not (Path(tmp)/"session-stats.jsonl").exists(), "unexpected metric log")
    with client(timeout=30) as q:
        ready(q)
        if public:
            warm(q, cases)
        require(q.guide_state() == public, "guide not restored")
    require(rows[0]["inputs"] == 2044 and rows[1]["inputs"] >= 2052
            and rows[2]["inputs"] == rows[1]["inputs"], "did not cross the boundary")
    require(rows[1]["identity"] == rows[2]["identity"] and rows[1]["answer"] == rows[2]["answer"],
            "different output with a fresh session ID")
    expect = [("cold", 0), ("hit", 2032) if new else ("config", 0), ("cold", 0)]
    require([(r["receipt"], r["skipped"]) for r in rows] == expect, "session ownership or reuse")
    out.with_suffix(".partial").replace(out)
    print("INDEX_SSE_OK", out.name)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("guide", type=Path)
    parser.add_argument("--run", choices=("before", "after"))
    parser.add_argument("--out", type=Path)
    args = parser.parse_args()
    initial, cases = seed(), fixtures(args.guide)
    if args.run:
        require(args.out is not None, "missing destination")
        run(initial, cases, args.out, args.run == "after")

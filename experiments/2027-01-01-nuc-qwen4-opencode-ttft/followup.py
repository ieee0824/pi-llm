"""Measure first useful SSE bytes with a repeated OpenCode conversation on the NUC."""
import argparse
from contextlib import closing
from http.client import HTTPConnection
import json
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
from time import monotonic
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2026-12-29-nuc-qwen-moe"))
import opencode_nuc as oc
from layout import require


def post(server, key, session, messages, row):
    body = dict(model=oc.MODEL, messages=messages, stream=True, max_tokens=8)
    headers = {"Authorization": "Bearer " + key, "Content-Type": "application/json",
               "x-opencode-session-id": session, "x-opencode-session": session}
    text = []
    with closing(HTTPConnection("127.0.0.1", server.server_port, timeout=120)) as conn:
        start = monotonic()
        conn.request("POST", "/v1/chat/completions", json.dumps(body), headers)
        with conn.getresponse() as reply:
            require(reply.status == 200, "HTTP error")
            for line in reply:
                if line == b"data: [DONE]\n":
                    break
                if not line.startswith(b"data: "):
                    continue
                event = json.loads(line[6:])
                require("error" not in event, "generation error")
                for choice in event["choices"]:
                    part = choice["delta"].get("content")
                    if part:
                        text.append(part)
                        if part.strip():
                            row.setdefault("first_http_s", monotonic() - start)
            else:
                raise ValueError("missing DONE")
    require("first_http_s" in row, "empty reply")
    return "".join(text)


def run(out):
    seed = [dict(role="user", content="次の識別子は無視してください。" + " plum"*128
                 + "\n1から順に奇数を10個、数字だけで答えてください。")]
    refs = {}
    generate = oc.terminal.generate
    results = []

    def observe(*args, **kwargs):
        result, header = generate(*args, **kwargs)
        results.append((result, header))
        return result, header

    for fast in (False, True):
        with TemporaryDirectory() as tmp, patch.dict(oc.os.environ), patch.object(oc.terminal, "generate", observe):
            for name in ("NUC_DRAFT", "NUC_SESSION_CACHE"):
                oc.os.environ.pop(name, None)
            home = Path(tmp)
            tracker = oc.session_cache.configured(home, automatic=fast)
            with oc.opencode_server(tracker, oc.opencode_draft.configured(), fast=fast) as (server, key):
                messages = seed
                for step in (["seed", "follow", "switch"] if fast else ["seed", "follow"]):
                    row = dict(fast=fast, step=step, ok=False)
                    try:
                        session = "ses_ttftCaseB" if step == "switch" else "ses_ttftCaseA"
                        answer = post(server, key, session, messages, row)
                        result, header = results.pop()
                        receipt = result.get("session", {})
                        _, _, proposed, accepted = result["draft"]
                        identity = (result["input"], result["limit"], result["tokens"], result["eog"], answer)
                        ref = refs.setdefault("seed" if step == "seed" else "follow", identity)
                        row.update(inputs=len(result["input"]), predictions=len(result["tokens"]),
                                   matches=identity == ref, first_s=result["received_s"][0],
                                   fixed=header[2], skipped=receipt.get("skipped", 0),
                                   reason=receipt.get("reason"), proposed=proposed, accepted=accepted)
                        require(row["matches"], "input, output, scores or stop changed")
                        if fast:
                            require(receipt.get("reason") == ("hit" if step == "follow" else "cold"),
                                    "unexpected session reuse")
                        if step == "seed":
                            messages = seed + [dict(role="assistant", content=answer),
                                               dict(role="user", content="続いて偶数を10個。")]
                        row["ok"] = True
                    finally:
                        line = json.dumps(row, allow_nan=False)
                        print(line, file=out, flush=True)
                        print(line, flush=True)
            require(not (home / "session-stats.jsonl").exists(), "unrequested metrics log")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path)
    with parser.parse_args().output.open("a", encoding="utf-8") as out:
        run(out)

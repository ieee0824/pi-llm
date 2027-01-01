"""Real NUC and OpenCode SSE adapter, no client-side tool execution."""
from contextlib import closing
from http.client import HTTPConnection
import json
from pathlib import Path
import sys
from tempfile import TemporaryDirectory

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2026-12-29-nuc-qwen-moe"))
import opencode_nuc as oc
from layout import require


def check(*, fast=False):
    keys = ["filePath", "content"]
    schema = dict(type="object", properties={k: dict(type="string") for k in keys}, required=keys)
    tool = dict(type="function", function=dict(name="write", parameters=schema))
    source = 'print("mint")'
    prompt = f"Use write once to create mint.py containing exactly this single line: {source}"
    body = dict(model=oc.MODEL, messages=[dict(role="user", content=prompt)], max_tokens=96,
                stream=True, tools=[tool], tool_choice="required")
    with TemporaryDirectory() as tmp:
        stats = Path(tmp) / "stats"
        tracker = oc.session_cache.Tracker(0, oc.session_cache.suffix_ids(), stats)
        with oc.opencode_server(tracker, oc.opencode_draft.configured(), fast=fast) as (server, key):
            require(server.draft is not None, "draft unavailable")
            with closing(HTTPConnection("127.0.0.1", server.server_port, timeout=120)) as conn:
                conn.request("POST", "/v1/chat/completions", json.dumps(body),
                             {"Authorization": "Bearer " + key, "Content-Type": "application/json"})
                with conn.getresponse() as reply:
                    require(reply.status == 200, "HTTP status")
                    data = [s[6:] for s in reply.read().splitlines() if s.startswith(b"data: ")]
        require(data and data.pop() == b"[DONE]", "incomplete SSE")
        choices = [c for s in data for c in json.loads(s)["choices"]]
        require(choices[-1]["finish_reason"] == "tool_calls" and
                not any(c["delta"].get("content") for c in choices), "unexpected content or finish")
        call, = [t for c in choices for t in c["delta"].get("tool_calls", [])]
        fn = call["function"]
        args = json.loads(fn["arguments"])
        require(fn["name"] == "write" and args["filePath"] == "mint.py"
                and args["content"] in (source, source+"\n"), "unexpected write proposal")
        row = json.loads(stats.read_text())
        require(server.draft.enabled, "helper failed")
        return {k: row[k] for k in ("inputs", "outputs", "draft_proposed", "draft_accepted")}


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--fast", action="store_true")
    print(json.dumps(check(fast=parser.parse_args().fast), allow_nan=False))

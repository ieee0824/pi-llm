"""Three synthetic SSE requests through the dedicated OpenCode launcher.

--offline uses the pinned local tokenizer and a simulated guest (loopback only).
--board requires an idle, fully prepared Qwen4 guest and clears its session cache.
"""
import argparse
from contextlib import ExitStack, closing
from http.client import HTTPConnection
import json
from pathlib import Path
import sys
import tempfile
import time
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-29-nuc-qwen-moe"))
import opencode_nuc as oc
from channel import SESSION_BYTES
from layout import require


def post(port, key, identity, messages):
    body = dict(model=oc.MODEL, messages=messages, max_tokens=6, stream=True,
                stream_options={"include_usage": True})
    headers = {"Authorization": "Bearer " + key, "Content-Type": "application/json",
               "x-opencode-session-id": identity, "x-opencode-session": identity}
    with closing(HTTPConnection("127.0.0.1", port, timeout=90)) as conn:
        conn.request("POST", "/v1/chat/completions", json.dumps(body), headers)
        with conn.getresponse() as reply:
            require(reply.status == 200 and reply.getheader("Content-Type") == "text/event-stream",
                    "invalid OpenCode HTTP response")
            lines = [s[6:] for s in reply.read().splitlines() if s.startswith(b"data: ")]
    require(lines and lines.pop() == b"[DONE]", "incomplete stream")
    frames = [json.loads(line) for line in lines]
    require(frames and all("error" not in f for f in frames), "OpenCode generation error")
    choices = [c for f in frames for c in f["choices"]]
    require(choices[-1]["finish_reason"] in ("length", "stop"), "unexpected completion")
    usage = frames[-1]["usage"]
    text = "".join(c["delta"].get("content", "") for c in choices)
    require(text.strip() and 1 <= usage["completion_tokens"] <= 6, "invalid generated response")
    return text, usage


def mock_guest(stack, suffix):
    # Patch at the LAN boundary. Real serialization, tokenization, HTTP/SSE,
    # session matching, cleanup and statistics all run as in the launcher.
    resident = {}

    def generate(ids, limit, pieces, emit, *, timeout, progress, session):
        scope, end, slots = session
        require(end == len(ids) - len(suffix) and limit == 6, "wrong session request")
        require(not resident or scope in resident, "missing switch clear")
        previous = resident.get(scope, [])
        match = oc.session_cache.compare(previous, ids, suffix)
        skipped = match["one" if slots == 1 else "two"]
        resident[scope] = ids
        start = time.monotonic()
        progress()
        emit("2 4 6")
        final = time.monotonic() - start
        details = dict(lcp=match["lcp"], skipped=skipped, bytes=slots * SESSION_BYTES,
                       reason="hit" if skipped else "cold")
        return dict(tokens=[(42,)]*6, received_s=[final*i/6 for i in range(1,7)],
                    ask_s=start, done_s=time.monotonic(), eog=False, session=details), None

    stack.enter_context(patch.object(oc, "guest_limits", return_value=oc.LIMITS))
    stack.enter_context(patch.object(oc.terminal, "client", side_effect=AssertionError("LAN disabled")))
    stack.enter_context(patch.object(oc.terminal, "vocabulary", return_value=[]))
    stack.enter_context(patch.object(oc.terminal, "generate", side_effect=generate))
    stack.enter_context(patch.object(oc.terminal, "clear_session", side_effect=resident.clear))
    return resident


def run(board, slots, draft=False):
    require(board or not draft, "draft check requires --board")
    with tempfile.TemporaryDirectory() as tmp, ExitStack() as stack:
        path = Path(tmp) / "stats.jsonl"
        tracker = oc.session_cache.Tracker(slots, oc.session_cache.suffix_ids(), path)
        if not board:
            resident = mock_guest(stack, tracker.suffix)
        with oc.opencode_server(tracker, oc.opencode_draft.configured() if draft else None) as (server, key):
            require(not draft or server.draft is not None, "draft support required")
            require(tracker.slots == slots, "EFI session support required")
            seed = [dict(role="user", content="Ignore these markers:" + " mint"*38 +
                         "\nList the first ten positive even numbers. Numbers only.")]
            a, b = "ses_sessionCheckA", "ses_sessionCheckB"
            first = post(server.server_port, key, a, seed)
            follow = seed + [dict(role="assistant", content=first[0]),
                             dict(role="user", content="Now give ten positive odd numbers.")]
            hit = post(server.server_port, key, a, follow)
            cold = post(server.server_port, key, b, follow)
            require(hit == cold, "reused and fresh HTTP answers differ")
        if board:
            with oc.terminal.client(timeout=10) as q:
                pages, state, _ = q.hello()
                require(pages == oc.terminal.COUNT, "resident model changed")
                q.ask("Q4 SESSION LAST", "ERROR Q4 session")
                plan, method = oc.terminal.preferred_decode(q)
                require(oc.terminal.cpu_mode(q) == (2, (plan, 4, 0))
                        and oc.terminal.prompt_groups(q)[0] == method, "unexpected production mode")
                q.state(state)
        else:
            require(not resident, "missing exit clear")
        data = path.read_text()
        require(all(value not in data for value in (a,b,key,"mint")), "non-metric data in log")
        stats = [json.loads(line) for line in data.splitlines()]
        require([s["reason"] for s in stats] == ["cold","hit","cold"], "scope isolation")
        if draft:
            require(all(0 <= s["draft_accepted"] <= s["draft_proposed"] for s in stats)
                    and server.draft.enabled, "disabled or inconsistent drafting")
        for s, (_, usage) in zip(stats, [first, hit, cold]):
            require(s["inputs"] == usage["prompt_tokens"] and s["outputs"] == usage["completion_tokens"]
                    and s["bytes"] == slots * SESSION_BYTES, "usage/count mismatch")
            require(0 < s["first_s"] <= s["last_s"] <= s["done_s"] <= s["http_s"]
                    and 0 < s["first_http_s"] <= s["http_s"], "invalid SSE timing")
        for s in (stats[0],stats[2]):
            require(s["previous"] == s["skipped"] == s["lcp"] == s["guest_lcp"] == 0,
                    "cross-session reuse")
        s = stats[1]
        require(s["previous"] == stats[0]["inputs"] and s["lcp"] == s["guest_lcp"]
                and 16 < s["skipped"] == s["one"] <= s["lcp"], "missing prefix hit")
        return dict(board=board, slots=slots, requests=stats)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--board", action="store_true")
    mode.add_argument("--offline", action="store_true")
    parser.add_argument("--slots", type=int, choices=(1,2), default=2)
    parser.add_argument("--draft", action="store_true", help="also require the Mac 0.5B helper on --board")
    args = parser.parse_args()
    print(json.dumps(run(args.board, args.slots, args.draft), indent=2, allow_nan=False))

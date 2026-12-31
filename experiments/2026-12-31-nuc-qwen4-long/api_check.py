"""One authenticated loopback request. Requires a resident extended guest."""
from http.client import HTTPConnection
import json
from pathlib import Path
import secrets
import sys
import threading

sys.path.insert(0, str(Path(__file__).resolve().parent.parent/"2026-12-29-nuc-qwen-moe"))
import opencode_nuc as api
from layout import require


def check():
    with api.ThreadingHTTPServer(("127.0.0.1", 0), api.Handler) as server:
        key = secrets.token_urlsafe(32)
        server.auth = ("Bearer " + key).encode()
        server.standalone = True
        server.busy = threading.Lock()
        server.limits = api.guest_limits()
        server.pieces = api.terminal.vocabulary()
        require(server.limits == (4096, 1024), "wrong EFI")
        body = dict(model=api.MODEL, stream=True, max_completion_tokens=160,
                    messages=[dict(role="user", content="Print all numbers from 1 to 300 in order, "
                                   "one per line. No code, no omissions.")])
        worker = threading.Thread(target=server.handle_request, daemon=True)
        worker.start()
        conn = HTTPConnection(*server.server_address, timeout=90)
        try:
            conn.request("POST", "/v1/chat/completions", json.dumps(body),
                         {"Authorization": server.auth.decode(), "Content-Type":"application/json"})
            resp = conn.getresponse()
            require(resp.status == 200, "HTTP request rejected")
            events = [s[6:] for s in resp.read().decode().splitlines() if s.startswith("data: ")]
            require(events.pop() == "[DONE]", "unfinished stream")
            usage = json.loads(events.pop())["usage"]
            finish = json.loads(events.pop())["choices"][0]["finish_reason"]
            require(usage["completion_tokens"] == 160 and finish == "length", "short stream")
            print(json.dumps(dict(limits=server.limits, usage=usage, finish=finish)))
        finally:
            conn.close()
            worker.join(timeout=2)


if __name__ == "__main__":
    check()

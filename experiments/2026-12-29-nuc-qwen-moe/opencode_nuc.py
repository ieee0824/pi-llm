"""Loopback Chat Completions API and OpenCode adapter for the resident Qwen4 guest."""
from contextlib import ExitStack, contextmanager, nullcontext
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import re
import secrets
import select
import shutil
import subprocess
import sys
import threading
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import terminal
import chat_tools
import opencode_draft
import session_cache
from layout import require

HOME = HERE.parents[1] / "build/nuc/opencode"
MODEL = "qwen4-35b-a3b"
GUIDE = "Answer the last user briefly in their language. Keep code complete and short. No tools."


LIMITS = (terminal.MAX_CTX, terminal.MAX_OUTPUT)
KEEPALIVE = 10
# Both endpoints verify the pinned tool description before reusing 256 positions.
PUBLIC_GUIDE = True


def guest_limits(tracker=None, draft=None, link=None):
    with terminal.connection(link, 10) as (q, (pages, state, _)):
        require(pages == terminal.COUNT, "Qwen4 upload incomplete")
        limits = q.limits()
        if draft:
            draft.probe(q)
        if tracker and tracker.slots and not q.clear_session():
            # A legacy EFI explicitly declined SESSION. Keep shadow metrics.
            tracker.slots = 0
        q.state(state)
        return limits


def prepare(body, *, standalone=False, limits=LIMITS, tool_chars=None, fast=False):
    require(isinstance(body, dict) and body.get("model") == MODEL, "unknown NUC model")
    require(not body.get("functions") and body.get("n", 1) == 1, "Use tools and n=1.")
    tools = chat_tools.schema(body)
    limit = body.get("max_completion_tokens", body.get("max_tokens", limits[1]))
    require(type(limit) is int and limit > 0, "invalid output limit")
    messages = body.get("messages")
    require(isinstance(messages, list), "missing messages")
    turns = []
    for msg in messages:
        require(isinstance(msg, dict), "invalid message")
        role = msg.get("role")
        # The dedicated agent's system text also contains local environment
        # details. Supply its short instruction locally instead.
        if not standalone and role in ("system", "developer"):
            continue
        require(role in ("user","assistant","developer","system","tool"), "Text only.")
        if role == "assistant" and msg.get("tool_calls"):
            require(isinstance(msg["tool_calls"],list), "invalid tool history")
            for entry in msg["tool_calls"]:
                require(isinstance(entry,dict) and isinstance(entry.get("function"),dict), "invalid call")
                fn = chat_tools.normalize_call(entry["function"])
                turns.append(("assistant call", json.dumps(fn, ensure_ascii=False)))
            continue
        value = msg.get("content")
        if isinstance(value, list):
            require(all(isinstance(p, dict) and p.get("type") == "text"
                        and isinstance(p.get("text"), str) for p in value), "Text only.")
            value = "\n".join(p["text"] for p in value)
        require(isinstance(value, str) and value.strip(), "empty message")
        turns.append((role, value))
    require(turns and turns[-1][0] in ("user","tool"), "missing user message")
    guide = "" if standalone else GUIDE
    if tools and fast and not standalone:
        guide = chat_tools.compact_instruction(tools, body.get("tool_choice", "auto") != "auto")
    elif tools:
        guide = chat_tools.instruction(tools, body.get("tool_choice","auto") != "auto",
                                       raw_write=not standalone)
        if not standalone:
            guide += (
                "\nTools run on macOS in the project root (.). Use project-relative paths."
                " Never guess a home or workspace path. If an absolute path is required,"
                " get it with pwd first. For a project overview, start with the root README"
                " or list . using glob."
            )
    if tool_chars is not None and not standalone:
        # Preserve every instruction and call. Give the latest result most
        # of the space, redistributing unused space from short results.
        results = [i for i, (role, _) in enumerate(turns) if role == "tool"]
        if results:
            latest = results.pop()
            for used, i in enumerate(sorted(results, key=lambda i: len(turns[i][1]))):
                text = turns[i][1]
                keep = min(len(text), tool_chars // (len(results) - used + 3))
                tool_chars -= keep
                if keep < len(text):
                    turns[i] = ("tool", text[:keep] + "\n[tool output truncated]")
            text = turns[latest][1]
            if len(text) > tool_chars:
                turns[latest] = ("tool", text[:tool_chars] + "\n[tool output truncated]")
            guide += "\nUse available excerpts. Mention omissions. Do not repeat the same large read."
    prompt = guide + "\n" + "\n".join(f"{role}: {text}" for role, text in turns)
    return prompt, min(limit, limits[1])


def encode_request(body, limits, standalone, *, fast=False):
    prompt, limit = prepare(body, limits=limits, standalone=standalone, fast=fast)
    compact = not standalone and any(m["role"] == "tool" for m in body["messages"])
    explicit = "max_completion_tokens" in body or "max_tokens" in body

    def encode(text):
        try:
            ids = terminal.encode_question(text, 1)
        except ValueError as exc:
            if str(exc) not in ("question bounds", "question length"):
                raise
            return None
        available = limits[0] + 1 - len(ids)
        if available < (limit if compact or explicit else 1):
            return None
        return ids, min(limit, available)

    full = encode(prompt)
    if full:
        return full
    require(compact, "question bounds")
    # Bound tokenizer work. Every candidate is checked with the real
    # template and tokenizer, including the omission notices.
    low, high, best = 0, min(len(prompt), limits[0] * 6), None
    for step in range(10):
        size = 0 if step == 0 else (low + high) // 2
        candidate, _ = prepare(body, limits=limits, tool_chars=size, fast=fast)
        encoded = encode(candidate)
        if encoded:
            best = encoded
            low = size + 1
        else:
            high = size - 1
        if low > high:
            break
    require(best is not None, "question bounds")
    return best


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def setup(self):
        super().setup()
        self.connection.settimeout(15)

    def reply(self, status, data):
        payload = json.dumps(data, ensure_ascii=False).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)

    def fail(self, status, message):
        self.reply(status, {"error": {"type": "invalid_request_error", "message": message}})

    def allowed(self, path):
        if self.path.split("?")[0] != path:
            self.fail(404, "Unknown endpoint")
            return False
        auth = self.headers.get("Authorization", "").encode()
        if not secrets.compare_digest(auth, self.server.auth):
            self.fail(401, "Unauthorized")
            return False
        return True

    def do_GET(self):
        if self.allowed("/v1/models"):
            self.reply(200, dict(object="list", data=[
                dict(id=MODEL, object="model", owned_by="nuc", created=0)]))

    def do_POST(self):
        if not self.allowed("/v1/chat/completions"):
            return
        self.owns_board = self.server.busy.acquire(False)
        self.pending_tracker = None
        self.wait_slot = None
        if not self.owns_board:
            slot = getattr(self.server, "waiter", None)
            if slot is None or not slot.acquire(False):
                return self.fail(409, "NUC is busy")
            self.wait_slot = slot
        try:
            self.complete()
        finally:
            if self.pending_tracker:
                self.pending_tracker.discard()
            if self.owns_board:
                self.server.busy.release()
            if self.wait_slot:
                self.wait_slot.release()

    def complete(self):
        received = time.monotonic()
        limits = getattr(self.server, "limits", LIMITS)
        try:
            size = int(self.headers.get("Content-Length", "0"))
            require(0 < size <= 1048576, "request size")
            body = json.loads(self.rfile.read(size))
            ids, limit = encode_request(body, limits, getattr(self.server, "standalone", False),
                                        fast=getattr(self.server, "fast", False))
            tools = chat_tools.schema(body)
        except (ValueError, RecursionError) as exc:
            detail = str(exc)
            if detail in ("question bounds", "question length", "request size"):
                detail = f"NUCの文脈上限は{limits[0]:,}位置です。/new で新しい会話を開始し、入力を短くしてください。"
            return self.fail(400, detail)
        except (RuntimeError, OSError, subprocess.SubprocessError):
            return self.fail(500, "Macの語彙ファイルを確認してください。")

        encoded = time.monotonic()
        stream = body.get("stream") is True
        live = stream and not getattr(self.server, "standalone", False)
        if not self.owns_board and not live:
            return self.fail(409, "NUC is busy")
        ident = dict(id="chatcmpl-" + secrets.token_hex(8), model=MODEL, created=int(time.time()))
        parts = []
        started = False
        disconnected = False
        last = time.monotonic()
        displayed = None

        def write(data):
            nonlocal disconnected, last
            if disconnected:
                return
            try:
                self.wfile.write(data)
                self.wfile.flush()
                last = time.monotonic()
            except OSError:
                # The guest has no cancel frame. Drain through DONE even
                # if the HTTP client has already gone away.
                disconnected = True

        def event(data):
            write(b"data: " + json.dumps(data).encode() + b"\n\n")

        def chunk(delta, finish=None):
            nonlocal displayed
            event(dict(**ident, object="chat.completion.chunk",
                       choices=[dict(index=0, delta=delta, finish_reason=finish)]))
            if displayed is None and (delta.get("content") or delta.get("tool_calls")):
                displayed = last

        def start():
            nonlocal started
            if not started:
                self.send_response(200)
                self.send_header("Content-Type", "text/event-stream")
                self.send_header("Cache-Control", "no-store")
                self.end_headers()
                started = True
                chunk({"role": "assistant"})

        def heartbeat():
            if live and time.monotonic() - last >= KEEPALIVE:
                # Valid empty delta, including while buffering a tool call.
                chunk({})

        # Match every opening accepted by chat_tools.parse after lstrip().
        # Required calls must stay buffered even if the model answers in prose.
        openings = ("{", "<write>", "<tool_call>", "```json")
        probing = (live and tools and getattr(self.server, "fast", False) is True
                   and body.get("tool_choice", "auto") == "auto")
        plain = False
        line_start = True
        possible_write = re.compile(r"^[^\S\n]*[<{]", re.MULTILINE)

        def emit(text):
            nonlocal probing, plain, line_start
            if not text:
                heartbeat()
                return
            if probing:
                parts.append(text)
                pending = "".join(parts)
                prefix = pending.lstrip()
                if prefix.startswith(openings):
                    probing = False
                elif not any(marker.startswith(prefix) for marker in openings):
                    probing, plain = False, True
                    text = pending
                    parts.clear()
                if not plain:
                    heartbeat()
                    return
            elif not stream or (tools and (not plain or parts)):
                parts.append(text)
                heartbeat()
                return
            if plain and "write" in tools:
                # A later proposal mixed with prose cannot be a tool call.
                # Hold that suffix so the unsaved-write warning precedes it.
                marker = possible_write.search(text, 0 if line_start else 1)
                if marker:
                    parts.append(text[marker.start():])
                    text = text[:marker.start()]
                    if not text:
                        heartbeat()
                        return
                if line_start or "\n" in text:
                    line_start = not text.rpartition("\n")[2].strip()
            start()
            chunk({"content": text})

        if live:
            start()
            while not self.owns_board and not disconnected:
                self.owns_board = self.server.busy.acquire(timeout=KEEPALIVE)
                heartbeat()
                if select.select([self.connection], [], [], 0)[0]:
                    return
            if disconnected:
                return
            if self.wait_slot:
                self.wait_slot.release()
                self.wait_slot = None
        options = {"progress": heartbeat} if live else {}
        ready = time.monotonic()
        dedicated = not getattr(self.server, "standalone", False)
        if dedicated and getattr(self.server, "link", None) is not None:
            options["link"] = self.server.link
        tracker = getattr(self.server, "tracker", None) if dedicated else None
        draft = getattr(self.server, "draft", None) if dedicated and limit >= 3 else None
        try:
            if tracker:
                self.pending_tracker = tracker
                options.update(tracker.begin(self.headers, ids))
            with draft.request() if draft else nullcontext() as drafter:
                if drafter is not None:
                    options["drafter"] = drafter
                result, header = terminal.generate(ids, limit, self.server.pieces, emit, timeout=10, **options)
            if tracker:
                tracker.accept(ids, result, header)
        except (EOFError, ValueError, RuntimeError, OSError) as exc:
            message = "NUCとの接続を確認してください。ほかのNUCクライアントは終了してください。"
            print("NUC:", type(exc).__name__, file=sys.stderr)
            if not started:
                return self.fail(503, message)
            event({"error": {"message": message}})
            return
        finish = "stop" if result["eog"] else "length"
        content = "".join(parts)
        fn = None
        if tools and not plain and result["eog"]:
            fn = chat_tools.parse(content, tools, raw_write=dedicated)
        if (dedicated and not fn and "write" in tools
                and re.search(r'(?m)^\s*(?:<write>|{\s*"name"\s*:\s*"write")', content)):
            content = "書き込み要求を解釈できず、OpenCodeに渡せませんでした。この応答では保存されていません。\n\n" + content
        if not fn and body.get("tool_choice", "auto") not in ("auto","none"):
            if started:
                return event({"error": {"message": "NUC did not produce a valid required tool call"}})
            return self.fail(400, "NUC did not produce a valid required tool call")
        msg = {"role": "assistant", "content": content}
        if fn:
            finish = "tool_calls"
            call = dict(id="call_" + secrets.token_hex(8), type="function", function=fn)
            msg.update(content=None, tool_calls=[call])
        n = len(result["tokens"])
        usage = dict(prompt_tokens=len(ids), completion_tokens=n, total_tokens=len(ids)+n)
        if stream:
            if tools:
                if fn:
                    start()
                    chunk({"tool_calls":[dict(index=0, **call)]})
                elif content:
                    start()
                    chunk({"content": content})
            if not started:
                return self.fail(400, "NUC returned no text")
            chunk({}, finish)
            event(dict(**ident, object="chat.completion.chunk", choices=[], usage=usage))
            write(b"data: [DONE]\n\n")
        else:
            self.reply(200, dict(**ident, object="chat.completion", usage=usage,
                                 choices=[dict(index=0, message=msg, finish_reason=finish)]))
            displayed = time.monotonic()
        if tracker and not disconnected:
            tracker.log(result, received, encoded, ready, displayed, time.monotonic())
            self.pending_tracker = None


def config(port, key, agent=False, limits=LIMITS):
    model = "nuc/" + MODEL
    permissions = {"*": "deny"}
    if agent:
        permissions.update(read="ask", edit="ask", bash="ask", grep="ask", glob="ask")
    return {
        "provider": {"nuc": {
            "npm": "@ai-sdk/openai-compatible", "name": "Intel NUC",
            "options": {"baseURL": f"http://127.0.0.1:{port}/v1", "apiKey": key, "timeout": 7200000 if limits[0] > 4096 else 600000},
            "models": {MODEL: {"name": "Qwen4 35B A3B (NUC)", "tool_call": agent,
                               "limit": {"context": limits[0], "output": limits[1]}}}
        }},
        "model": model, "small_model": model, "enabled_providers": ["nuc"],
        "agent": {"nuc": {"mode": "primary", "prompt": "Use tools when necessary." if agent else GUIDE,
                          "permission": permissions},
                  "title": {"disable": True}, "summary": {"disable": True}},
        "default_agent": "nuc", "autoupdate": False, "share": "disabled",
        "snapshot": False, "compaction": {"auto": False}
    }


def serve():
    port = int(os.environ.get("NUC_API_PORT", "24042"))
    require(1 <= port <= 65535, "invalid port")
    key = os.environ.get("NUC_API_KEY")
    if not key:
        HOME.mkdir(parents=True, exist_ok=True)
        path = HOME / "api-key"
        if not path.exists():
            with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w") as out:
                print(secrets.token_urlsafe(32), file=out)
        require(path.is_file() and not path.is_symlink() and not path.stat().st_mode & 0o077,
                "API key file must be private")
        key = path.read_text().strip()
        print("API key file", path, flush=True)
    require(key and key.isascii() and key.isprintable(), "invalid API key")
    with ThreadingHTTPServer(("127.0.0.1", port), Handler) as server:
        server.standalone = True
        server.auth = ("Bearer " + key).encode()
        server.busy = threading.Lock()
        server.limits = guest_limits()
        server.pieces = terminal.vocabulary()
        print(f"http://127.0.0.1:{port}/v1  {MODEL}  Ctrl+C to stop", flush=True)
        server.serve_forever()


def find_opencode():
    executable = shutil.which("opencode")
    if executable:
        return os.path.abspath(executable)
    binary = HOME / "node_modules/opencode-darwin-arm64/bin/opencode"
    if binary.is_file() and os.access(binary, os.X_OK):
        return str(binary)
    sys.exit("OpenCode がありません。nuc/QWEN4.md の導入手順を確認してください。")


def opencode_cmd(executable, args, version):
    modern = version.strip().removeprefix("opencode ").lstrip("v").startswith("2.")
    if modern and not args:
        # The v2 TUI takes the model and agent from the per-launch config.
        return [executable, "--standalone"]
    cmd = [executable]
    if args:
        cmd.extend(["run", "--title", "NUC"])
    if not modern:
        cmd.append("--pure")
    cmd.extend(["--agent", "nuc", "--model", "nuc/" + MODEL])
    if args:
        cmd.extend(["--", " ".join(args)])
    return cmd


@contextmanager
def opencode_server(tracker, draft=None, *, fast=False):
    """One private OpenCode process with a fresh loopback URL and API key."""
    with ExitStack() as cleanup, ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server:
        key = secrets.token_urlsafe(32)
        server.auth = ("Bearer " + key).encode()
        server.busy = threading.Lock()
        server.waiter = threading.Lock()
        server.fast = fast
        server.link = cleanup.enter_context(terminal.OpenCodeLink()) if fast else None
        server.tracker = tracker
        server.limits = guest_limits(tracker, draft, server.link)
        server.draft = draft if draft and draft.enabled else None
        if tracker or server.draft or server.link:
            # Join active handlers before the final clear or process exit.
            server.daemon_threads = False
        if server.tracker:
            server.tracker.link = server.link
            server.tracker.guide = fast and PUBLIC_GUIDE
            cleanup.callback(server.tracker.discard)
        server.pieces = terminal.vocabulary()
        if fast and server.draft:
            # Share the verified vocabulary with the assistant's cached map.
            server.draft.target = tuple(server.pieces)
            server.draft.overlap = opencode_draft.OVERLAP_DEFAULT
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            yield server, key
        finally:
            server.shutdown()


def main(args):
    if args == ["--serve"]:
        return serve()
    agent = args[:1] == ["--agent-mode"]
    if agent:
        args = args[1:]
    executable = find_opencode()
    work = Path.cwd() if agent else HOME / "work"
    work.mkdir(parents=True, exist_ok=True)
    env = {k:v for k,v in os.environ.items() if not k.startswith("OPENCODE_")}
    for k in ("data", "cache", "state", "config"):
        env[f"XDG_{k.upper()}_HOME"] = str(HOME / k)
    env.update(OPENCODE_DISABLE_MODELS_FETCH="1", OPENCODE_DISABLE_AUTOUPDATE="1",
               OPENCODE_DISABLE_PROJECT_CONFIG="1", OPENCODE_DISABLE_CLAUDE_CODE="1")
    version = subprocess.check_output([executable, "--version"], env=env, text=True, timeout=15)
    cmd = opencode_cmd(executable, args, version)
    mode = os.environ.get("NUC_OPENCODE_FAST", "1")
    require(mode in ("0", "1"), "NUC_OPENCODE_FAST: 0, 1")
    fast = mode == "1"
    # A single text-only 'run' cannot have a follow-up. Retain its fixed
    # header instead of saving a conversation that would be discarded.
    tracker = session_cache.configured(HOME, automatic=fast and (agent or not args))
    with opencode_server(tracker, opencode_draft.configured(), fast=fast) as (server, key):
        env["OPENCODE_CONFIG_CONTENT"] = json.dumps(config(server.server_port, key, agent, server.limits))
        return subprocess.run(cmd, cwd=work, env=env).returncode


if __name__ == "__main__":
    try:
        sys.exit(main(sys.argv[1:]))
    except KeyboardInterrupt:
        sys.exit(130)
    except (OSError, ValueError, RuntimeError) as exc:
        sys.exit(terminal.display(str(exc)))

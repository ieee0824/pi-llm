"""Exercise the local OpenCode boundary with no network or model."""
from contextlib import contextmanager, nullcontext
import io
import json
from email.message import Message
from pathlib import Path
import sys
import tempfile
import threading
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import opencode_nuc as oc


class Adapter(unittest.TestCase):
    def test_path_precedes_local_install(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(oc, "HOME", Path(tmp)):
            local = Path(tmp) / "node_modules/opencode-darwin-arm64/bin/opencode"
            local.parent.mkdir(parents=True)
            for binary in (local, Path(tmp) / "opencode"):
                binary.touch(mode=0o755)
            with patch.dict(oc.os.environ, PATH=tmp):
                self.assertEqual(oc.find_opencode(), str(Path(tmp) / "opencode"))
            with patch.dict(oc.os.environ, PATH=str(Path(tmp) / "missing")):
                self.assertEqual(oc.find_opencode(), str(local))

    def test_opencode_cli_versions(self):
        self.assertIn("--pure", oc.opencode_cmd("oc", [], "1.19.6"))
        self.assertEqual(oc.opencode_cmd("oc", [], "opencode v2.5.1\n"), ["oc", "--standalone"])
        cmd = oc.opencode_cmd("oc", ["ping"], "2.5.1")
        self.assertNotIn("--pure", cmd)
        self.assertIn("nuc/" + oc.MODEL, cmd)
        self.assertEqual(cmd[-2:], ["--", "ping"])

    def setUp(self):
        self.body = dict(model=oc.MODEL, max_tokens=4096, stream=True, messages=[
            dict(role="system", content="machine paths"),
            dict(role="user", content="314"),
            dict(role="assistant", content="OK"),
            dict(role="user", content=[dict(type="text", text="何番？")])])

    def test_text_history_and_ceiling(self):
        prompt, limit = oc.prepare(self.body)
        self.assertEqual(prompt, oc.GUIDE + "\nuser: 314\nassistant: OK\nuser: 何番？")
        self.assertEqual(limit, 1024)
        self.assertEqual(oc.prepare(self.body, limits=(2048,128))[1], 128)
        for pair in ((2048,128), (4096,1024), (32768,1024)):
            cfg = oc.config(10000, "dummy", limits=pair)
            model = cfg["provider"]["nuc"]["models"][oc.MODEL]
            self.assertEqual(model["limit"], dict(context=pair[0], output=pair[1]))
        self.assertEqual(oc.prepare(dict(self.body, max_completion_tokens=5))[1], 5)

    def test_reject_unsupported_inputs(self):
        for change in (dict(model="other"), dict(max_tokens=0), dict(max_tokens=True),
                       dict(tools=["edit"]), dict(messages=[]),
                       dict(messages=[dict(role="user", content=[dict(type="image")])])):
            with self.assertRaises(ValueError):
                oc.prepare(dict(self.body, **change))

    def test_profile(self):
        cfg = oc.config(10000, "dummy")
        self.assertEqual(cfg["enabled_providers"], ["nuc"])
        self.assertEqual(cfg["agent"]["nuc"]["permission"], {"*": "deny"})
        self.assertEqual(cfg["provider"]["nuc"]["options"]["baseURL"], "http://127.0.0.1:10000/v1")

    def test_agent_requires_consent(self):
        cfg = oc.config(10000, "dummy", agent=True)
        policy = cfg["agent"]["nuc"]["permission"]
        self.assertEqual(policy["*"], "deny")
        for name in ("read", "edit", "bash"):
            self.assertEqual(policy[name], "ask")

    def enable_read(self):
        spec = dict(type="object", properties=dict(filePath=dict(type="string")),
                    required=["filePath"])
        self.body["tools"] = [dict(type="function", function=dict(name="read", parameters=spec))]
        return dict(name="read", arguments=dict(filePath="a.py"))

    def test_project_context_only_for_opencode_tools(self):
        self.enable_read()
        prompt, _ = oc.prepare(self.body)
        self.assertIn("project root (.)", prompt)
        self.assertIn("project-relative paths", prompt)
        self.assertNotIn("machine paths", prompt)
        self.assertNotIn(str(Path.cwd()), prompt)
        api, _ = oc.prepare(self.body, standalone=True)
        self.assertNotIn("project root (.)", api)
        self.assertIn("machine paths", api)

    def test_reject_undeclared_incomplete_or_mixed_calls(self):
        call = self.enable_read()
        tools = oc.chat_tools.schema(self.body)
        for data in [dict(call,name="bash"), dict(call,arguments={}),
                     dict(call,arguments=dict(filePath=3)),dict(call,arguments=dict(filePath="x",n=1))]:
            self.assertIsNone(oc.chat_tools.parse(json.dumps(data), tools))
        self.assertIsNone(oc.chat_tools.parse("example " + json.dumps(call), tools))
        self.assertEqual(oc.chat_tools.schema(dict(self.body,tool_choice="none")), {})

    def test_raw_write_opencode_only(self):
        code = 'package main\nimport "fmt"\nfunc main() {\n\tfmt.Println("a\\nb")\n}\n'
        raw = "<write>\ndigit_sum_range.go\n" + code + "</write>"
        for key in ("path", "filePath"):
            props = {k: {"type": "string"} for k in (key, "content")}
            spec = dict(properties=props, required=list(props))
            self.body["tools"] = [dict(type="function", function=dict(name="write", parameters=spec))]
            tools = oc.chat_tools.schema(self.body)
            self.assertIn("<write>", oc.prepare(self.body)[0])
            self.assertNotIn("<write>", oc.prepare(self.body, standalone=True)[0])
            self.assertIsNone(oc.chat_tools.parse(raw, tools))
            for bad in ("example " + raw, raw + raw, raw[:-1], raw + " prose",
                        "<write>\n\ncode\n</write>", "<write>\nx\n```go\nx\n```\n</write>"):
                self.assertIsNone(oc.chat_tools.parse(bad, tools, raw_write=True))
            def run(ids, limit, pieces, emit, timeout, progress=None):
                emit(raw)
                return dict(tokens=[1, 2], eog=True), None
            with patch.object(oc.terminal, "encode_question", return_value=[7]), \
                    patch.object(oc.terminal, "generate", side_effect=run):
                _, wire = self.request()
            events = [json.loads(line[6:]) for line in wire.splitlines() if line.startswith(b"data: {")]
            self.assertEqual(events[-2]["choices"][0]["finish_reason"], "tool_calls")
            fn = events[1]["choices"][0]["delta"]["tool_calls"][0]["function"]
            self.assertEqual(fn["name"], "write")
            self.assertEqual(json.loads(fn["arguments"]), {key: "digit_sum_range.go", "content": code})

    def test_write_with_literal_go_quotes_and_trailing_claim(self):
        tools = {"write": ({"path": {"type": "string"}, "content": {"type": "string"}},
                           ["path", "content"], "")}
        line = (r'{"name":"write","arguments":{"path":"dream_checker.go","content":"package main\n'
                r'import "fmt"\nvar words = []string{"dream", "dreamer", "erase", "eraser"}\n'
                r'func main() {\n\tfmt.Println("NO")\n}\n"}}')
        text = line + "\n\n修正しました。問題点は末尾です。\n\ngo run dream_checker.go"
        self.assertIsNone(oc.chat_tools.parse(text, tools))
        fn = oc.chat_tools.parse(text, tools, raw_write=True)
        self.assertEqual(json.loads(fn["arguments"]), dict(path="dream_checker.go", content=(
            'package main\nimport "fmt"\nvar words = []string{"dream", "dreamer", "erase", "eraser"}\n'
            'func main() {\n\tfmt.Println("NO")\n}\n')))
        for bad in ("example " + text, line + "\nexample", line + "\n" + line,
                    text + "\n" + line, line[:-1], line.replace("dream_checker", "../dream_checker"),
                    line.replace("write", "shell"), line.replace("content", "x"),
                    line[:-2] + ',"path":"other.go"}}', line.replace(r"\n", r"\z")):
            with self.subTest(bad=bad):
                self.assertIsNone(oc.chat_tools.parse(bad, tools, raw_write=True))

    def test_dream_checker_write_with_revision_note(self):
        # Qwen sometimes emits source quotes literally but escapes LF and TAB.
        # The explanation and example command must never reach the file.
        code = ('package main\n\nimport (\n\t"bufio"\n\t"fmt"\n\t"os"\n)\n\n'
                'var words = []string{"dream", "dreamer", "erase", "eraser"}\n\n'
                'func main() {\n\tscanner := bufio.NewScanner(os.Stdin)\n'
                '\tscanner.Scan()\n\tfmt.Println("YES")\n}\n')
        line = (r'{"name":"write","arguments":{"path":"dream_checker.go","content":"'
                + code.replace("\n", r"\n").replace("\t", r"\t") + '"}}')
        note = "\n\n修正版を出力しました。変更点：\n\n- sort を削除\n\ngo run dream_checker.go"
        text = line + note
        spec = dict(properties={k: {"type": "string"} for k in ("path", "content")},
                    required=["path", "content"])
        self.body["tools"] = [dict(type="function", function=dict(name="write", parameters=spec))]
        tools = oc.chat_tools.schema(self.body)
        self.assertIsNone(oc.chat_tools.parse(text, tools))
        for bad in ("例です。\n" + text, text + "\n" + line, text + "\n<write>\nx\ny\n</write>",
                    text + "\n<tool_call>", line + "\n\n保存しませんでした。",
                    line.replace("dream_checker.go", "../dream_checker.go") + note):
            with self.subTest(bad=bad):
                self.assertIsNone(oc.chat_tools.parse(bad, tools, raw_write=True))

        def run(ids, limit, pieces, emit, timeout, progress=None):
            emit(line)
            emit(note)
            return dict(tokens=[1, 2], eog=complete), None

        with patch.object(oc.terminal, "encode_question", return_value=[7]), \
                patch.object(oc.terminal, "generate", side_effect=run):
            complete = True
            _, wire = self.request()
            events = [json.loads(x[6:]) for x in wire.splitlines() if x.startswith(b"data: {")]
            self.assertEqual(events[-2]["choices"][0]["finish_reason"], "tool_calls")
            fn = events[1]["choices"][0]["delta"]["tool_calls"][0]["function"]
            self.assertEqual(fn["name"], "write")
            self.assertEqual(json.loads(fn["arguments"]), {"path": "dream_checker.go", "content": code})
            self.body["stream"] = False
            reply = json.loads(self.request()[1])["choices"][0]
            self.assertIsNone(reply["message"]["content"])
            self.assertEqual([c["function"] for c in reply["message"]["tool_calls"]], [fn])
            complete = False
            cut = json.loads(self.request()[1])["choices"][0]
            self.assertEqual(cut["finish_reason"], "length")
            self.assertNotIn("tool_calls", cut["message"])
            self.assertIn("保存されていません", cut["message"]["content"])

    def test_read_with_string_arguments_after_shell(self):
        self.enable_read()
        props = self.body["tools"][0]["function"]["parameters"]["properties"]
        props["limit"] = {"type": "integer"}
        self.body["messages"].extend([
            dict(role="assistant", tool_calls=[dict(function=dict(
                name="bash", arguments=json.dumps({"command": "ls -la"})))]),
            dict(role="tool", content="README.md"),
        ])
        prompt, _ = oc.prepare(self.body)
        self.assertIn('"arguments": {"command": "ls -la"}', prompt)
        args = dict(filePath="README.md", limit=80)
        def run(ids, limit, pieces, emit, timeout, progress=None):
            emit(json.dumps(dict(name="read", arguments=json.dumps(args))))
            return dict(tokens=[1, 2], eog=True), None
        with patch.object(oc.terminal, "encode_question", return_value=[7]), \
                patch.object(oc.terminal, "generate", side_effect=run):
            _, wire = self.request()
        events = [json.loads(line[6:]) for line in wire.splitlines() if line.startswith(b"data: {")]
        self.assertEqual(events[-2]["choices"][0]["finish_reason"], "tool_calls")
        fn = events[1]["choices"][0]["delta"]["tool_calls"][0]["function"]
        self.assertEqual(fn["name"], "read")
        self.assertEqual(json.loads(fn["arguments"]), args)
        tools = oc.chat_tools.schema(self.body)
        for bad in ("{", "[]", "null", "{}", json.dumps(json.dumps(args)),
                    json.dumps(dict(args, limit=True)), json.dumps(dict(args, extra=1))):
            with self.subTest(bad=bad):
                self.assertIsNone(oc.chat_tools.parse(json.dumps(dict(fn, arguments=bad)), tools))

    def test_stream_call_and_followup(self):
        call = self.enable_read()
        def run(ids,limit,pieces,emit,timeout,progress=None):
            emit(json.dumps(call))
            return dict(tokens=[1,2],eog=True),None
        with patch.object(oc.terminal,"encode_question",return_value=[7]), \
                patch.object(oc.terminal,"generate",side_effect=run):
            _, wire = self.request()
            events = [json.loads(line[6:]) for line in wire.splitlines() if line.startswith(b"data: {")]
            self.assertEqual(events[-2]["choices"][0]["finish_reason"], "tool_calls")
            streamed = events[1]["choices"][0]["delta"]["tool_calls"][0]
            self.assertEqual(json.loads(streamed["function"]["arguments"]),call["arguments"])
            self.body["stream"] = False
            msg = json.loads(self.request()[1])["choices"][0]["message"]
            self.assertIsNone(msg["content"])
            self.body["messages"].extend([msg,dict(role="tool",content="answer = 42",
                tool_call_id=msg["tool_calls"][0]["id"])])
            prompt,_ = oc.prepare(self.body,standalone=True)
            self.assertIn("machine paths",prompt)
            self.assertIn("assistant call",prompt)
            self.assertIn("tool: answer = 42",prompt)

    def request(self, auth="Bearer dummy", busy=False, server=None, writer=None, headers=None):
        h = object.__new__(oc.Handler)
        h.server = server or SimpleNamespace(auth=b"Bearer dummy", busy=threading.Lock(), pieces=[])
        h.connection = object()
        if busy:
            h.server.busy.acquire()
        h.path = "/v1/chat/completions"
        body = json.dumps(self.body).encode()
        h.headers = {"Authorization":auth, "Content-Length":str(len(body)), **(headers or {})}
        h.rfile, h.wfile = io.BytesIO(body), writer or io.BytesIO()
        h.request_version = "HTTP/1.1"
        h.requestline = "POST /v1/chat/completions HTTP/1.1"
        h.do_POST()
        if server is None:
            self.assertEqual(h.server.busy.locked(), busy)
        return h.wfile.getvalue().split(b"\r\n\r\n", 1)

    def preview(self, pieces, *, fast=True, standalone=False, eog=True):
        server = SimpleNamespace(auth=b"Bearer dummy", busy=threading.Lock(), pieces=[],
                                 fast=fast, standalone=standalone)
        output = io.BytesIO()
        seen = []

        def run(ids, limit, vocabulary, emit, timeout, progress=None):
            for piece in pieces:
                emit(piece)
                payload = output.getvalue()
                self.assertNotIn(b'"tool_calls":', payload)
                seen.append(payload.count(b'"content":'))
            return dict(tokens=[1]*len(pieces), eog=eog), None

        with patch.object(oc.terminal, "encode_question", return_value=[7]), \
                patch.object(oc.terminal, "generate", side_effect=run):
            _, wire = self.request(server=server, writer=output)
        frames = [json.loads(s[6:]) for s in wire.splitlines() if s.startswith(b"data: {")]
        choices = [c for f in frames for c in f.get("choices", [])]
        text = "".join(c["delta"].get("content", "") for c in choices)
        calls = [call for c in choices for call in c["delta"].get("tool_calls", [])]
        if not any("error" in f for f in frames):
            self.assertEqual(wire.count(b"data: [DONE]"), 1)
            self.assertEqual(frames[-1]["usage"]["completion_tokens"], len(pieces))
            self.assertEqual(sum(c["finish_reason"] is not None for c in choices), 1)
        return seen, text, calls, frames

    def test_preview_streams_plain_text_once_after_disambiguation(self):
        self.enable_read()
        pieces = ["", " \n", "```", "py", "thon\n", "答え", "\n```"]
        seen, text, calls, frames = self.preview(pieces)
        self.assertEqual(seen, [0, 0, 0, 1, 2, 3, 4])
        self.assertEqual(text, "".join(pieces))
        self.assertFalse(calls)
        self.assertEqual(frames[-2]["choices"][0]["finish_reason"], "stop")
        for options in (dict(fast=False), dict(standalone=True)):
            seen, text, calls, _ = self.preview(pieces, **options)
            self.assertFalse(any(seen))
            self.assertEqual(text, "".join(pieces))
            self.assertFalse(calls)

    def test_preview_buffers_calls_and_never_exposes_required_prose(self):
        call = json.dumps(self.enable_read())
        for wrapped in (call, "<tool_call>" + call + "</tool_call>", "```json\n" + call + "\n```"):
            seen, text, calls, _ = self.preview(list(" \n" + wrapped))
            self.assertFalse(any(seen))
            self.assertEqual(text, "")
            self.assertEqual([c["function"]["name"] for c in calls], ["read"])
        for choice in ("required", dict(type="function", function=dict(name="read"))):
            self.body["tool_choice"] = choice
            seen, text, calls, frames = self.preview(["違う", "応答"])
            self.assertFalse(any(seen) or text or calls)
            self.assertIn("error", frames[-1])

    def test_preview_never_reinterprets_late_write_as_call(self):
        spec = dict(properties={k: {"type": "string"} for k in ("path", "content")},
                    required=["path", "content"])
        self.body["tools"] = [dict(type="function", function=dict(name="write", parameters=spec))]
        proposal = "<write>\na.py\npass\n</write>"
        seen, text, calls, _ = self.preview(list(proposal))
        self.assertFalse(any(seen) or text)
        self.assertEqual([c["function"]["name"] for c in calls], ["write"])
        for suffix in (proposal, '{"name":"write","arguments":{"path":"a.py","content":"pass"}}'):
            for pieces in (["例です。\n", "  ", suffix[:1], suffix[1:]], ["例です。\n  " + suffix]):
                seen, text, calls, _ = self.preview(pieces)
                self.assertEqual(seen[0], 1)
                self.assertFalse(calls)
                self.assertTrue(text.startswith("例です。\n"))
                self.assertEqual(text.count(suffix), 1)
                self.assertLess(text.index("保存されていません"), text.index(suffix))
        seen, text, calls, frames = self.preview(list(proposal), eog=False)
        self.assertFalse(any(seen) or calls)
        self.assertIn("保存されていません", text)
        self.assertEqual(frames[-2]["choices"][0]["finish_reason"], "length")

    def test_preview_disconnect_does_not_interrupt_generation(self):
        self.enable_read()
        events = []

        class Closed(io.BytesIO):
            def write(self, data):
                if b'"content":' in data:
                    events.append("closed")
                    raise BrokenPipeError()
                return super().write(data)

        def run(ids, limit, pieces, emit, timeout, progress):
            emit("one")
            emit("two")
            events.append("done")
            return dict(tokens=[1, 2], eog=True), None

        server = SimpleNamespace(auth=b"Bearer dummy", busy=threading.Lock(), fast=True, pieces=[])
        with patch.object(oc.terminal, "encode_question", return_value=[7]), \
                patch.object(oc.terminal, "generate", side_effect=run):
            self.request(writer=Closed(), server=server)
        self.assertEqual(events, ["closed", "done"])
        self.assertFalse(server.busy.locked())

    def test_draft_scoped_to_generation_and_only_complete_tool_calls(self):
        call = self.enable_read()
        reservation = ("a"*32, 65, 2)
        tracker = Mock()
        tracker.begin.return_value = {"session": reservation}
        server = SimpleNamespace(auth=b"Bearer dummy", busy=threading.Lock(), tracker=tracker, pieces=[])
        drafts, events = [], []

        @contextmanager
        def request():
            self.assertTrue(server.busy.locked())
            drafts.append(object())
            events.append("open")
            yield drafts[-1]
            events.append("close")

        def run(ids, limit, pieces, emit, timeout, progress, session, drafter):
            self.assertIs(drafter, drafts[-1])
            self.assertEqual(session, reservation)
            events.append("run")
            progress()
            emit(json.dumps(call))
            return dict(tokens=[1, 2, 3], eog=len(drafts) == 1), None

        server.draft = SimpleNamespace(request=request)
        tracker.accept.side_effect = lambda *a: events.append("accept")
        with patch.object(oc.terminal, "encode_question", return_value=[7]*67), \
                patch.object(oc.terminal, "generate", side_effect=run):
            for finish in ("tool_calls", "length"):
                _, data = self.request(server=server)
                frames = [json.loads(s[6:]) for s in data.splitlines() if s.startswith(b"data: {")]
                choices = [c for f in frames for c in f["choices"]]
                self.assertEqual(choices[-1]["finish_reason"], finish)
                calls = [c for choice in choices for c in choice["delta"].get("tool_calls", [])]
                self.assertEqual(len(calls), 1 if finish == "tool_calls" else 0)
                self.assertFalse(server.busy.locked())
        self.assertIsNot(drafts[0], drafts[1])
        self.assertEqual(events, ["open", "run", "close", "accept"]*2)

    def test_no_drafter_for_standalone_short_or_unavailable(self):
        server = SimpleNamespace(auth=b"Bearer dummy", busy=threading.Lock(), draft=Mock(), pieces=[])
        server.draft.request.return_value = nullcontext(None)
        self.body["stream"] = False
        with patch.object(oc.terminal, "encode_question", return_value=[7]), \
                patch.object(oc.terminal, "generate", return_value=(dict(tokens=[1], eog=True), None)) as run:
            for standalone, limit, attempts in ((True, 3, 0), (False, 2, 0), (False, 3, 1)):
                server.draft.request.reset_mock()
                server.standalone = standalone
                self.body["max_tokens"] = limit
                self.assertIn(b"200", self.request(server=server)[0])
                self.assertNotIn("drafter", run.call_args.kwargs)
                self.assertEqual(server.draft.request.call_count, attempts)
        self.assertEqual(run.call_count, 3)

    def test_busy_stream_waits_then_uses_one_board(self):
        server = SimpleNamespace(auth=b"Bearer dummy", busy=threading.Lock(),
                                 waiter=threading.Lock(), pieces=[])
        server.busy.acquire()
        calls = iter([True, False])
        def ready(*args):
            if not next(calls):
                return [], [], []
            self.assertTrue(server.waiter.locked())
            self.assertIn(b"409", self.request(server=server)[0])
            server.busy.release()
            return [], [], []
        def run(ids, limit, pieces, emit, timeout, progress):
            self.assertTrue(server.busy.locked())
            self.assertFalse(server.waiter.locked())
            progress()
            emit("ok")
            return dict(tokens=[1], eog=True), None
        with patch.object(oc, "KEEPALIVE", 0), patch.object(oc.terminal, "encode_question", return_value=[7]), \
                patch.object(oc.select, "select", side_effect=ready), \
                patch.object(oc.terminal, "generate", side_effect=run):
            head, data = self.request(server=server)
        self.assertIn(b"200", head)
        self.assertIn(b'"delta": {}', data)
        self.assertEqual(data.count(b'"content": "ok"'), 1)
        self.assertFalse(server.busy.locked() or server.waiter.locked())

    def test_checkpoint_candidates_before_template(self):
        suffix = (71, 72, 73, 74, 75, 76, 77)
        previous = [7] * 4059 + list(suffix)
        current = [7] * 4175 + list(suffix)
        compare = oc.session_cache.compare
        self.assertEqual(compare(previous, current, suffix),
                         dict(lcp=4059, one=4048, two=4048, body_end=4175))
        current[4047] = 8
        self.assertEqual(compare(previous, current, suffix),
                         dict(lcp=4047, one=0, two=4032, body_end=4175))
        self.assertEqual(compare(previous, previous, suffix)["one"], 4048)
        self.assertEqual(compare(previous, current[:-1], suffix),
                         dict(lcp=0, one=0, two=0, body_end=0))
        for size, expected in [(16,0), (32,0), (33,32), (48,32), (49,48)]:
            ids = [7] * size + list(suffix)
            self.assertEqual(compare(ids, ids, suffix)["one"], expected)
        for size, expected in [(49,32), (65,0)]:
            before = [7] * size + list(suffix)
            shorter = [7] * (size-1) + list(suffix)
            self.assertEqual(compare(before, shorter, suffix)["two"], expected)

    def test_session_requires_unambiguous_identity(self):
        get = oc.session_cache.conversation_id
        self.assertIsNone(get({}))
        self.assertIsNone(get({"x-opencode-session-id": "bad"}))
        headers = Message()
        headers["X-OpenCode-Session"] = "ses_abcdefgh"
        headers["X-OpenCode-Session-Id"] = "ses_abcdefgh"
        self.assertEqual(get(headers), "ses_abcdefgh")
        headers["X-OpenCode-Session-Id"] = "ses_abcdefgh"
        self.assertIsNone(get(headers))
        self.assertIsNone(get({"x-opencode-session": "ses_abcdefgh",
                               "x-opencode-session-id": "ses_abcdefghX"}))

    def test_session_shadow_and_legacy(self):
        q = SimpleNamespace(hello=lambda: (oc.terminal.COUNT, "saved", True),
                            limits=lambda: oc.LIMITS, clear_session=lambda: False,
                            state=lambda s: self.assertEqual(s, "saved"))
        with tempfile.TemporaryDirectory() as tmp, patch.dict(oc.os.environ, NUC_SESSION_CACHE="0"):
            self.assertIsNone(oc.session_cache.configured(Path(tmp)))
            oc.os.environ["NUC_SESSION_CACHE"] = "2"
            with patch.object(oc.session_cache, "suffix_ids", return_value=(1,2)), \
                    patch.object(oc.terminal, "client") as client:
                tracker = oc.session_cache.configured(Path(tmp))
                client.return_value.__enter__.return_value = q
                self.assertEqual(oc.guest_limits(tracker), oc.LIMITS)
            self.assertEqual(tracker.slots, 0)
            headers = {"x-opencode-session-id": "ses_abcdefgh"}
            ids = [7]*65 + [1,2]
            self.assertEqual(tracker.begin(headers, ids), {})
            tracker.accept(ids, dict(tokens=[(9,), (10,)]), (1, 1, 16, 0))
            self.assertEqual(tracker.begin(headers, ids + [9,1,2]), {})
            self.assertEqual(tracker.stats["one"], 64)
            self.assertTrue(tracker.stats["generation_match"])
            self.assertEqual(tracker.begin({}, ids), {})
            self.assertEqual(tracker.stats["lcp"], 0)

    def test_session_followup_stats_and_switch(self):
        self.enable_read()
        ids = [17391]*65+[1,2]
        sessions = []
        def run(ids, limit, pieces, emit, timeout, progress, session):
            sessions.append(session)
            progress()
            stamp = oc.time.monotonic()
            emit('{"name":"read","arguments":{"filePath":"private-file"}}')
            hit = len(sessions) == 2
            return dict(tokens=[(5,)], eog=True, ask_s=stamp, done_s=oc.time.monotonic(),
                        received_s=[0.001], session=dict(lcp=len(ids) if hit else 0,
                        skipped=64 if hit else 0, bytes=0, reason="hit" if hit else "cold")), None
        with tempfile.TemporaryDirectory() as tmp, patch.object(oc.terminal, "clear_session") as clear, \
                patch.object(oc.terminal, "encode_question", return_value=ids), \
                patch.object(oc.terminal, "generate", side_effect=run):
            path = Path(tmp) / "stats"
            tracker = oc.session_cache.Tracker(2, (1,2), path)
            server = SimpleNamespace(auth=b"Bearer dummy", busy=threading.Lock(), tracker=tracker, pieces=[])
            for suffix in ("abcdefgh","abcdefgh","ijklmnop"):
                headers = {"x-opencode-session-id": "ses_" + suffix}
                self.assertIn(b'"tool_calls"', self.request(server=server, headers=headers)[1])
            clear.assert_called_once_with()
            self.assertEqual(sessions[0], sessions[1])
            self.assertNotEqual(sessions[0], sessions[2])
            self.assertEqual(sessions[0][1:], (65,2))
            raw = path.read_text()
            for secret in ("private-file", "ses_", sessions[0][0], "[17391,"):
                self.assertNotIn(secret, raw)
            entries = [json.loads(line) for line in raw.splitlines()]
            self.assertEqual([x["lcp"] for x in entries], [0, len(ids), 0])
            self.assertEqual([x["skipped"] for x in entries], [0,64,0])
            self.assertGreaterEqual(entries[1]["http_s"], entries[1]["first_http_s"])
            self.assertEqual(path.stat().st_mode & 0o077, 0)

    def test_session_dropped_reader_clears_after_drain(self):
        events = []
        class Closed(io.BytesIO):
            def write(self, data):
                if b'"content":' in data:
                    raise BrokenPipeError()
                return super().write(data)
        @contextmanager
        def request():
            yield object()
            events.append("close")
        def run(ids, limit, pieces, emit, timeout, progress, session, drafter):
            emit("one")
            events.append("done")
            return dict(tokens=[(5,)], eog=True), None
        with tempfile.TemporaryDirectory() as tmp, \
                patch.object(oc.terminal, "clear_session", side_effect=lambda: events.append("clear")), \
                patch.object(oc.terminal, "encode_question", return_value=[7]*64+[1,2]), \
                patch.object(oc.terminal, "generate", side_effect=run):
            tracker = oc.session_cache.Tracker(1, (1,2), Path(tmp) / "stats")
            server = SimpleNamespace(auth=b"Bearer dummy", busy=threading.Lock(), tracker=tracker, pieces=[])
            server.draft = SimpleNamespace(request=request)
            self.request(server=server, headers={"x-opencode-session-id":"ses_abcdefgh"}, writer=Closed())
            self.assertEqual(events, ["done","close","clear"])
            self.assertIsNone(tracker.scope)
            self.assertFalse(tracker.previous)
            self.assertFalse(tracker.path.exists())

    def test_cancelled_wait_does_not_submit(self):
        server = SimpleNamespace(auth=b"Bearer dummy", busy=threading.Lock(),
                                 waiter=threading.Lock(), pieces=[], draft=Mock())
        server.busy.acquire()
        with patch.object(oc, "KEEPALIVE", 0), patch.object(oc.terminal, "encode_question", return_value=[7]), \
                patch.object(oc.select, "select", return_value=([1], [], [])), \
                patch.object(oc.terminal, "generate") as run:
            self.request(server=server)
            run.assert_not_called()
            server.draft.request.assert_not_called()
        self.assertTrue(server.busy.locked())
        self.assertFalse(server.waiter.locked())

    def test_closed_http_reader_does_not_interrupt_guest(self):
        class Closed(io.BytesIO):
            def write(self, data):
                if b'"content":' in data:
                    raise BrokenPipeError()
                return super().write(data)
        drained = []
        def run(ids, limit, pieces, emit, timeout, progress):
            emit("one")
            emit("two")
            drained.append(True)
            return dict(tokens=[1,2], eog=True), None
        with patch.object(oc.terminal, "encode_question", return_value=[7]), \
                patch.object(oc.terminal, "generate", side_effect=run):
            self.request(writer=Closed())
        self.assertEqual(drained, [True])

    def test_authorization_and_exclusion(self):
        with patch.object(oc.terminal, "encode_question") as encode:
            self.assertIn(b"401", self.request(auth="")[0])
            self.assertIn(b"409", self.request(busy=True)[0])
            encode.assert_not_called()

    def test_context_error_before_generation(self):
        with patch.object(oc.terminal, "encode_question", side_effect=ValueError("question bounds")):
            head, body = self.request()
            self.assertIn(b"400", head)
            self.assertIn(b"/new", body)

    def test_only_opencode_tool_results_can_be_shortened(self):
        self.enable_read()
        self.body["messages"].extend([
            dict(role="tool", content="listing " * 1000),
            dict(role="assistant", tool_calls=[dict(function=dict(
                name="read", arguments='{"filePath":"README.md","limit":80}'))]),
            dict(role="tool", content="README " * 1000),
        ])
        def encode(text, limit):
            if len(text) > 4096:
                raise ValueError("question bounds")
            return list(map(ord, text))
        with patch.object(oc.terminal, "encode_question", side_effect=encode):
            ids, n = oc.encode_request(self.body, (4096, 1024), False)
            prompt = "".join(map(chr, ids))
            self.assertEqual(n, 1024)
            self.assertLessEqual(len(ids) + n - 1, 4096)
            self.assertIn("user: 何番？", prompt)
            self.assertIn("README.md", prompt)
            self.assertEqual(prompt.count("[tool output truncated]"), 2)
            self.assertGreater(prompt.count("README "), prompt.count("listing "))
            with self.assertRaisesRegex(ValueError, "question bounds"):
                oc.encode_request(self.body, (4096, 1024), True)
            self.body["messages"][0] = dict(role="user", content="x" * 5000)
            with self.assertRaisesRegex(ValueError, "question bounds"):
                oc.encode_request(self.body, (4096, 1024), False)

    def test_small_tool_reply_keeps_original_prompt(self):
        self.enable_read()
        self.body["messages"].append(dict(role="tool", content="README.md"))
        prompt, _ = oc.prepare(self.body)
        with patch.object(oc.terminal, "encode_question", return_value=[7]) as encode:
            self.assertEqual(oc.encode_request(self.body, (4096, 1024), False), ([7], 1024))
            encode.assert_called_once_with(prompt, 1)

    def test_remaining_context(self):
        self.body["stream"] = False
        with patch.object(oc.terminal, "encode_question", return_value=[7]*32768), \
                patch.object(oc.terminal, "generate", return_value=({"tokens":[1], "eog":False}, None)) as run:
            self.assertIn(b"400", self.request()[0])
            run.assert_not_called()
            del self.body["max_tokens"]
            self.assertIn(b"200", self.request()[0])
            self.assertEqual(run.call_args.args[1], 1)

    def test_stream_and_json(self):
        def run(ids, limit, pieces, emit, timeout, progress=None):
            emit("")
            emit("答")
            emit("え")
            return dict(tokens=[0,1,2], eog=True), None
        with patch.object(oc.terminal, "encode_question", return_value=[7,8]), \
                patch.object(oc.terminal, "generate", side_effect=run):
            head, data = self.request()
            self.assertIn(b"text/event-stream", head)
            events = data.decode().strip().split("\n\n")
            self.assertEqual(events.pop(), "data: [DONE]")
            frames = [json.loads(item.removeprefix("data: ")) for item in events]
            self.assertEqual(frames[-1]["usage"]["total_tokens"], 5)
            self.assertEqual(frames[-2]["choices"][0]["finish_reason"], "stop")
            self.assertEqual("".join(x["choices"][0]["delta"]["content"] for x in frames[1:3]), "答え")
            self.body["stream"] = False
            response = json.loads(self.request()[1])
            self.assertEqual(response["choices"][0]["message"]["content"], "答え")


if __name__ == "__main__":
    unittest.main()

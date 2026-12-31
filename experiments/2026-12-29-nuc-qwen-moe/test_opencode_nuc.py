"""Exercise the local OpenCode boundary with no network or model."""
import io
import json
from pathlib import Path
import sys
import threading
from types import SimpleNamespace
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import opencode_nuc as oc


class Adapter(unittest.TestCase):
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
        for pair in ((2048,128), (4096,1024)):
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

    def test_reject_undeclared_incomplete_or_mixed_calls(self):
        call = self.enable_read()
        tools = oc.chat_tools.schema(self.body)
        for data in [dict(call,name="bash"), dict(call,arguments={}),
                     dict(call,arguments=dict(filePath=3)),dict(call,arguments=dict(filePath="x",n=1))]:
            self.assertIsNone(oc.chat_tools.parse(json.dumps(data), tools))
        self.assertIsNone(oc.chat_tools.parse("example " + json.dumps(call), tools))
        self.assertEqual(oc.chat_tools.schema(dict(self.body,tool_choice="none")), {})

    def test_stream_call_and_followup(self):
        call = self.enable_read()
        def run(ids,limit,pieces,emit,timeout):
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

    def request(self, auth="Bearer dummy", busy=False):
        h = object.__new__(oc.Handler)
        h.server = SimpleNamespace(auth=b"Bearer dummy", busy=threading.Lock(), pieces=[])
        if busy:
            h.server.busy.acquire()
        h.path = "/v1/chat/completions"
        body = json.dumps(self.body).encode()
        h.headers = {"Authorization":auth, "Content-Length":str(len(body))}
        h.rfile, h.wfile = io.BytesIO(body), io.BytesIO()
        h.request_version = "HTTP/1.1"
        h.requestline = "POST /v1/chat/completions HTTP/1.1"
        h.do_POST()
        self.assertEqual(h.server.busy.locked(), busy)
        return h.wfile.getvalue().split(b"\r\n\r\n", 1)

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

    def test_remaining_context(self):
        self.body["stream"] = False
        with patch.object(oc.terminal, "encode_question", return_value=[7]*4096), \
                patch.object(oc.terminal, "generate", return_value=({"tokens":[1], "eog":False}, None)) as run:
            self.assertIn(b"400", self.request()[0])
            run.assert_not_called()
            del self.body["max_tokens"]
            self.assertIn(b"200", self.request()[0])
            self.assertEqual(run.call_args.args[1], 1)

    def test_stream_and_json(self):
        def run(ids, limit, pieces, emit, timeout):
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

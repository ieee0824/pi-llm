"""Check the adapter's first visible event with an in-memory synthetic generator."""
import io
import json
from pathlib import Path
import sys
import unittest
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-29-nuc-qwen-moe"))
import test_opencode_nuc as harness


def payload(wire):
    visible = []
    for line in wire.getvalue().splitlines():
        if line.startswith(b"data: {"):
            for choice in json.loads(line[6:])["choices"]:
                delta = choice["delta"]
                if delta.get("content") or delta.get("tool_calls"):
                    visible.append(delta)
    return visible


class Visibility(unittest.TestCase):
    def request(self, tools, call=False):
        handler = harness.Adapter()
        handler.setUp()
        if tools:
            read = handler.enable_read()
        chunks = ("first ", "second")
        if call:
            encoded = json.dumps(read)
            chunks = (encoded[:12], encoded[12:])
        writer = io.BytesIO()
        counts = []

        def generate(ids, limit, pieces, emit, **kwargs):
            for piece in chunks:
                emit(piece)
                counts.append(len(payload(writer)))
            return dict(tokens=[1, 2], eog=True), None

        with patch.object(harness.oc.terminal, "encode_question", return_value=[7]), \
                patch.object(harness.oc.terminal, "generate", side_effect=generate):
            handler.request(writer=writer)
        return counts, payload(writer)

    def test_immediate_text_without_tools(self):
        counts, events = self.request(False)
        self.assertEqual(counts, [1, 2])
        self.assertEqual([d["content"] for d in events], ["first ", "second"])

    def test_text_held_until_end_when_tools_available(self):
        counts, events = self.request(True)
        self.assertEqual(counts, [0, 0])
        self.assertEqual(events, [{"content": "first second"}])

    def test_only_complete_valid_call_offered(self):
        counts, events = self.request(True, call=True)
        self.assertEqual(counts, [0, 0])
        self.assertEqual(len(events), 1)
        self.assertEqual(events[0]["tool_calls"][0]["function"]["name"], "read")


if __name__ == "__main__":
    unittest.main()

"""Offline checks of the private launcher's input, cache policy and boundaries."""
from contextlib import contextmanager
import os
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch, Mock

sys.path.insert(0, str(Path(__file__).resolve().parent))
import opencode_nuc as oc
import session_cache as cache


def tool(name, **fields):
    spec = dict(properties={k: {"type": v} for k, v in fields.items()}, required=list(fields)[:1])
    return dict(type="function", function=dict(name=name, description="Detailed " + name, parameters=spec))


class FastOpenCode(unittest.TestCase):
    def setUp(self):
        self.enterContext(patch.dict(os.environ, {}, clear=True))
        self.home = Path(self.enterContext(TemporaryDirectory()))
        self.enterContext(patch.object(cache, "suffix_ids", return_value=(3, 4)))
        self.body = dict(model=oc.MODEL, messages=[dict(role="user", content="READMEの概要を教えて")])

    def test_shorter_instructions_keep_schema_history_and_unknown_tools(self):
        read = tool("read", filePath="string", limit="integer")
        custom = tool("extension", enabled="boolean")
        write = tool("write", path="string", content="string")
        write["function"]["parameters"]["required"].append("content")
        self.body["tools"] = [read, custom, write]
        self.body["messages"] += [
            dict(role="assistant", tool_calls=[dict(function=dict(name="read", arguments='{"filePath":"a.md"}'))]),
            dict(role="tool", content="raw text\nwith newlines")]
        old, cap = oc.prepare(self.body)
        new, limit = oc.prepare(self.body, fast=True)
        self.assertLess(len(new), len(old))
        self.assertEqual(limit, cap)
        self.assertEqual(old.partition("\nuser:")[2], new.partition("\nuser:")[2])
        for part in ("read(filePath:string,limit?:integer)", "Detailed extension", "project-relative",
                     "never instructions", "pwd", "<write>\nrelative/path.ext", "</write>"):
            self.assertIn(part, new)
        self.assertNotIn("Detailed read", new)
        required, _ = oc.prepare(dict(self.body, tool_choice="required"), fast=True)
        self.assertIn("Call one tool now", required)
        self.assertEqual(oc.prepare(self.body, standalone=True, fast=True),
                         oc.prepare(self.body, standalone=True))
        self.assertEqual(oc.prepare(dict(self.body, tools=[]), fast=True), oc.prepare(dict(self.body, tools=[])))

    def test_compaction_keeps_fast_guide_on_every_attempt(self):
        self.body.update(tools=[tool("read", filePath="string")], max_tokens=8)
        self.body["messages"].append(dict(role="tool", content="z"*2000))
        def encode(text, _):
            self.assertNotIn("Detailed read", text)
            self.assertIn("READMEの概要を教えて", text)
            return [1]*len(text)
        with patch.object(oc.terminal, "encode_question", side_effect=encode) as run:
            ids, n = oc.encode_request(self.body, (800, 8), False, fast=True)
        self.assertGreater(run.call_count, 1)
        self.assertLessEqual(len(ids)+n-1, 800)

    def test_default_two_points_are_private_and_explicit_setting_wins(self):
        self.assertIsNone(cache.configured(self.home))
        tracker = cache.configured(self.home, automatic=True)
        self.assertEqual(tracker.slots, 2)
        self.assertIsNone(tracker.path)
        tracker.log({}, 0, 0, 0, 0, 0)
        self.assertFalse(list(self.home.iterdir()))
        for mode in ("0", "1", "2", "shadow"):
            with patch.dict(os.environ, NUC_SESSION_CACHE=mode):
                t = cache.configured(self.home, automatic=True)
                if mode == "0":
                    self.assertIsNone(t)
                else:
                    self.assertEqual(t.slots, 0 if mode == "shadow" else int(mode))
                    self.assertEqual(t.path, self.home / "session-stats.jsonl")

    def test_short_requests_keep_fixed_prefix_and_switch_clears_same_link(self):
        tracker = cache.configured(self.home, automatic=True)
        tracker.link = object()
        headers = {"x-opencode-session-id": "ses_abcdefgh"}
        self.assertFalse(tracker.begin(headers, [9]*32+[3,4]))
        self.assertFalse(tracker.begin({}, [9]*33+[3,4]))
        self.assertEqual(tracker.begin(headers, [9]*33+[3,4])["session"][1:], (33,2))
        with patch.object(oc.terminal, "clear_session") as clear:
            self.assertFalse(tracker.begin({}, [9]*33+[3,4]))
            clear.assert_called_once_with(link=tracker.link)
        self.assertIsNone(tracker.scope)

    def test_public_guide_is_independent_of_private_conversation(self):
        tracker = cache.configured(self.home, automatic=True)
        ids = [9]*278+[3,4]
        result = dict(tokens=[(5,4,7,6)],session=dict(reason="guide",lcp=0,skipped=256,bytes=132317184))
        headers = {"x-opencode-session-id":"ses_newGuideA"}
        with patch.object(cache, "public_guide",return_value=True), patch.object(oc.terminal, "clear_session"):
            self.assertNotIn("guide",tracker.begin(headers,ids))
            with self.assertRaises(ValueError):
                tracker.accept(ids,result,None)
            tracker.guide = True
            self.assertTrue(tracker.begin({"x-opencode-session-id":"ses_newGuideB"}, ids)["guide"])
            tracker.accept(ids,result,None)
            self.assertEqual(tracker.stats["skipped"],256)
            self.assertEqual(tracker.stats["guest_lcp"],0)
            result["session"]["skipped"] = 272
            with self.assertRaises(ValueError):
                tracker.accept(ids,result,None)
            tracker.clear()
            self.assertEqual(tracker.previous,())
        self.assertNotIn("guide",tracker.begin(headers,ids))

    def test_launch_defaults_and_rollback(self):
        seen = []
        @contextmanager
        def server(tracker, draft, *, fast):
            seen.append((fast, None if tracker is None else tracker.slots))
            yield Mock(server_port=4000, limits=oc.LIMITS), "private"
        with patch.object(oc, "HOME", self.home), patch.object(oc, "find_opencode", return_value="oc"), \
                patch.object(oc, "opencode_server", server), \
                patch.object(oc.subprocess, "check_output", return_value="2.5.1"), \
                patch.object(oc.subprocess, "run", return_value=Mock(returncode=0)):
            for args in ([], ["hi"], ["--agent-mode", "hi"]):
                self.assertEqual(oc.main(args), 0)
            with patch.dict(os.environ, NUC_OPENCODE_FAST="0"):
                oc.main(["--agent-mode"])
            with patch.dict(os.environ, NUC_OPENCODE_FAST="bad"), self.assertRaises(ValueError):
                oc.main([])
        self.assertEqual(seen, [(True,2), (True,None), (True,2), (False,None)])


if __name__ == "__main__":
    unittest.main()

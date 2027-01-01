"""Exercise optional local drafting without a model, an OpenCode process or a board."""
from contextlib import closing, nullcontext, redirect_stderr
import io
import os
from pathlib import Path
import subprocess
import sys
from threading import Event
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import channel
import opencode_draft as draft
import opencode_nuc as oc
import terminal
from test_channel import Fake, token


class OpenCodeDraftTests(unittest.TestCase):
    def setUp(self):
        self.log = self.enterContext(redirect_stderr(io.StringIO()))
        self.enterContext(patch.dict(os.environ, {}, clear=True))
        self.d = draft.configured()
        self.q = Mock()
        self.q.hello.return_value = channel.COUNT, channel.STATE, 1
        self.q.limits.return_value = oc.LIMITS
        self.q.ask.return_value = "Q4 DRAFT 1 3"
        self.enterContext(patch.object(draft, "DEFAULT_HELPER", Path(sys.executable)))
        self.enterContext(patch.object(draft, "DEFAULT_MODEL", Path(__file__)))

    def test_defaults_and_opt_out(self):
        self.assertEqual(self.d.policy, "utility")
        with patch.object(terminal, "client", return_value=nullcontext(self.q)):
            self.assertEqual(oc.guest_limits(draft=self.d), oc.LIMITS)
            self.assertTrue(self.d.enabled)
            self.q.ask.assert_called_once_with("Q4 DRAFT")
            self.q.ask.reset_mock()
            os.environ["NUC_DRAFT"] = "off"
            self.assertIsNone(draft.configured())
            oc.guest_limits(draft=draft.configured())
            self.q.ask.assert_not_called()
        os.environ["NUC_DRAFT"] = "pipeline"
        self.assertEqual(draft.configured().policy, "pipeline")
        os.environ["NUC_DRAFT"] = "invalid"
        with self.assertRaises(ValueError):
            draft.configured()

    def test_missing_files_legacy_and_invalid_receipt(self):
        self.q.ask.return_value = "ERROR Q4 command"
        self.d.probe(self.q)
        self.assertFalse(self.d.enabled)
        self.q.ask.return_value = "Q4 DRAFT 1 4"
        with self.assertRaises(ValueError):
            self.d.probe(self.q)
        self.q.ask.return_value = "Q4 DRAFT 1 3"
        for name in ("DEFAULT_MODEL", "DEFAULT_HELPER"):
            with patch.object(draft, name, Path(__file__) / "missing"):
                self.d.probe(self.q)
                self.assertFalse(self.d.enabled)

    def test_startup_failure_disables_until_next_launch(self):
        self.d.probe(self.q)
        with patch.object(draft, "SmallDraft") as factory:
            factory.return_value.__enter__.side_effect = subprocess.CalledProcessError(1, "secret")
            for _ in range(2):
                with self.d.request() as worker:
                    self.assertIsNone(worker)
            factory.assert_called_once()
        self.assertNotIn("secret", self.log.getvalue())

    def test_no_retry_or_suppression_of_guest_error_even_on_helper_exit_failure(self):
        self.d.probe(self.q)
        with patch.object(draft, "SmallDraft") as factory:
            factory.return_value.__exit__.side_effect = BrokenPipeError("local")
            with self.assertRaisesRegex(EOFError, "target"):
                with self.d.request() as worker:
                    self.assertIsNotNone(worker)
                    raise EOFError("target")
            factory.return_value.__exit__.assert_called_once()
        self.assertIsNone(self.d.worker)
        self.assertFalse(self.d.enabled)

    def test_start_in_parallel_and_offer_only_when_ready(self):
        self.d.probe(self.q)
        self.d.overlap = True
        started, release = Event(), Event()

        def slow(ids):
            started.set()
            self.assertTrue(release.wait(5))

        with patch.object(draft, "SmallDraft") as factory:
            helper = factory.return_value.__enter__.return_value
            helper.prime.side_effect = slow
            helper.propose.return_value = [42]
            with self.d.request() as worker:
                self.assertFalse(factory.called)
                ids = [7]
                worker.prime(ids)
                try:
                    self.assertTrue(started.wait(5))
                    ids.append(8)
                    self.assertEqual(worker.propose([11], 6), [])
                    worker.ahead()
                    helper.ahead.assert_not_called()
                    helper.propose.assert_not_called()
                finally:
                    release.set()
                worker.pending.result(timeout=5)
                helper.prime.assert_called_once_with([7])
                self.assertEqual(worker.propose([11,12], 5), [42])
                helper.propose.assert_called_once_with([11,12], 5)
                worker.ahead()
                helper.ahead.assert_called_once()
            factory.return_value.__exit__.assert_called_once()
        self.assertIsNone(self.d.worker)

    def test_parallel_target_disconnect_cleanup(self):
        self.d.probe(self.q)
        self.d.overlap = True
        with patch.object(draft, "SmallDraft") as factory:
            factory.return_value.__exit__.side_effect = BrokenPipeError("local")
            with self.assertRaisesRegex(EOFError, "target"):
                with self.d.request() as worker:
                    worker.prime([1])
                    raise EOFError("target")
            factory.return_value.__exit__.assert_called_once()
            self.assertTrue(worker.pending.done())
        self.assertIsNone(self.d.worker)
        self.assertFalse(self.d.enabled)

    def test_parallel_helper_failure_keeps_the_request(self):
        self.d.probe(self.q)
        self.d.overlap = True
        with patch.object(draft, "SmallDraft") as factory:
            factory.return_value.__enter__.side_effect = RuntimeError("private")
            with self.d.request() as worker:
                worker.prime([7])
                worker.pending.result(timeout=5)
                self.assertEqual(worker.propose([12], 3), [])
                worker.ahead()
            with self.d.request() as worker:
                self.assertIsNone(worker)
            factory.assert_called_once()
        self.assertNotIn("private", self.log.getvalue())

    def test_parallel_wire_does_not_wait_for_helper(self):
        self.d.probe(self.q)
        self.d.overlap = True
        wire = Fake("Q4 DRAFT 1 3", "Q4 START 1 3", token(0,8), "Q4 DRAFT 1 2",
                    token(1,9), token(2,10), "Q4 END 3 0 8", "Q4 DONE")
        release = Event()
        with closing(channel.Channel(wire)) as q, patch.object(draft, "SmallDraft") as factory:
            helper = factory.return_value.__enter__.return_value
            helper.prime.side_effect = lambda ids: release.wait(5)
            with self.d.request() as worker:
                try:
                    result, _ = q.decode([7],3,False,drafter=worker)
                    self.assertEqual([int(x[0]) for x in result["tokens"]], [8,9,10])
                    self.assertFalse(worker.pending.done())
                finally:
                    release.set()
            helper.propose.assert_not_called()
            factory.return_value.__exit__.assert_called_once()
        self.assertEqual(wire.sent, [b"Q4 DRAFT\n", b"Q4 DRAFT ASK 3 0 7\n", b"Q4 OFFER 1\n"])

    def test_failure_after_offer_keeps_confirmed_tokens_and_session(self):
        self.d.probe(self.q)
        prefix = "Q4 PREFIX 1 0 0 0"
        wire = Fake(prefix, "Q4 PREFILL mix4 0 0", "Q4 DRAFT 1 3", "Q4 SESSION 1 2",
                    "Q4 SESSION READY", "Q4 START 1 5", token(0, 8), "Q4 DRAFT 1 4",
                    token(1, 9), token(2, 11), "Q4 DRAFT 3 2", token(3, 12), token(4, 13),
                    "Q4 END 5 0 8", "Q4 DONE", "Q4 SESSION LAST 0 0 0 0 0 short",
                    "Q4 SPEC LAST 1 0 1 1", prefix, "Q4 PREFILL mix4 0 0", channel.STATE)
        out = []
        with closing(channel.Channel(wire)) as q, \
                patch.object(terminal, "client", return_value=nullcontext(q)), \
                patch.object(q, "hello", return_value=self.q.hello.return_value), \
                patch.object(terminal, "configure", return_value=(2, "mix4")) as setup, \
                patch.object(draft, "SmallDraft") as factory, self.d.request() as worker:
            helper = factory.return_value.__enter__.return_value
            helper.propose.return_value = [9]
            helper.ahead.side_effect = BrokenPipeError("private")
            result, _ = terminal.generate([7], 5, [str(i).encode() for i in range(14)],
                                          out.append, drafter=worker, session=("a"*32, 1, 1))
            setup.assert_called_once_with(q, None, False, q8=None, prefill=None, auto_opt=True)
            helper.propose.assert_called_once_with([8], 4)
        self.assertEqual(out, ["8", "9", "11", "12", "13", ""])
        self.assertEqual(result["draft"], (1, 0, 1, 1))
        self.assertEqual(result["session"]["reason"], "short")
        self.assertEqual([s for s in wire.sent if b"ASK" in s], [b"Q4 DRAFT ASK 5 0 7\n"])
        self.assertIn(b"Q4 OFFER 3\n", wire.sent)
        self.assertNotIn("private", self.log.getvalue())
        self.assertFalse(self.d.enabled)
        self.assertIsNone(self.d.worker)


if __name__ == "__main__":
    unittest.main()

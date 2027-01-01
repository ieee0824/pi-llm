"""Model-free token bridge, budget, confidence and prefix tests."""
from pathlib import Path
import sys
import io
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
from small import Bridge, SmallDraft, CODER, END, USER


class Proposals(unittest.TestCase):
    def setUp(self):
        coder = [bytes([i]) for i in range(256)] + [b"assistant", b"user", b"def", b"only in coder"]
        self.bridge = Bridge([b"def", b"user", b"xyz", b"\xff", b"\n"], coder)

    def test_byte_mapping_and_unmapped(self):
        self.assertEqual(list(self.bridge.forward([0, 2, 3])), [258, 120, 121, 122, 255])
        self.assertEqual(self.bridge.choose([(258, .8), (259, 1), (10, 1)], 4, "eager"), [0])
        self.assertEqual(self.bridge.choose([(CODER, 1)], 2, "pair"), [])

    def test_only_draft_prompt_is_shortened(self):
        ids = [1]*13 + USER + [0]*1000 + END
        expected = [CODER+1, 257, 10] + [258]*512 + [CODER+2, 10, CODER+1, 256, 10]
        self.assertEqual(self.bridge.prompt(ids), expected)
        self.assertEqual(len(ids), 1023)

    def test_confidence_budget_and_width(self):
        g = [(258, .81), (257, .8), (10, .99)]
        self.assertEqual(self.bridge.choose(g, 4, "select"), [0, 1, 4])
        self.assertEqual(self.bridge.choose(g, 3, "select"), [0])
        self.assertEqual(self.bridge.choose(g, 4, "pair"), [0])
        g[1] = (257, .79)
        self.assertEqual(self.bridge.choose(g, 4, "select"), [0])
        self.assertEqual(self.bridge.choose(g[1:], 4, "select"), [])
        self.assertEqual(self.bridge.choose(g, 4, "eager"), [0, 1, 4])
        self.assertEqual(self.bridge.choose(g, 1, "eager"), [])

    def test_correction_is_not_the_unverified_tail(self):
        d = SmallDraft("unused", "unused", "select")
        d.bridge = self.bridge
        d.pending = None
        d._send = Mock()
        d._read = Mock(side_effect=[[], [(258, .9)]*3, [(257, .3)]])
        d.prime([1])
        self.assertEqual(d.propose([0], 20), [0, 0, 0])
        d.ahead()
        d._send.assert_called_with(d.base + [258], 7)
        self.assertEqual(d.propose([0, 1], 19), [])
        d._send.assert_called_with(d.base + [258, 257], 3)
        self.assertEqual(d.stats()["proposed"], 3)
        self.assertEqual(d.stats()["skipped"], 1)

    def test_cost_model_compares_all_available_lengths(self):
        choose = self.bridge.choose
        self.assertEqual(choose([(258, .59)], 4, "utility"), [])
        self.assertEqual(choose([(258, .65)], 4, "utility"), [0])
        guesses = [(258, .98), (257, .96), (10, .75)]
        self.assertEqual(choose(guesses, 4, "utility"), [0, 1, 4])
        self.assertEqual(choose(guesses, 3, "utility"), [0])
        guesses[1] = (257, .42)
        self.assertEqual(choose(guesses, 4, "utility"), [0])

    def test_bad_helper_reply(self):
        d = SmallDraft("unused", "unused")
        d.proc = Mock()
        d.pending = 1
        with patch("small.select.select", return_value=([1], [], [])):
            for frame in (b"", b"2 nan\n", b"-1 .2\n", b"2 0.9 3 1\n", b"3 2\n"):
                d.proc.stdout.readline.return_value = frame
                d.pending = 1
                with self.assertRaises(ValueError):
                    d._read()

    def pipeline(self, policy="pipeline"):
        d = SmallDraft("unused", "unused", policy)
        d.bridge = self.bridge
        d.pending = None
        d.proc = Mock()
        d.proc.stdout = io.BytesIO(b"\n258 1 257 .92 10 .85 258 1\n257 .99\n")
        with patch("small.select.select", return_value=([1], [], [])):
            d.prime([1])
        return d

    def test_only_committed_prefix_consumes_forecast(self):
        with patch("small.select.select", return_value=([1], [], [])):
            d = self.pipeline()
            self.assertEqual(d.propose([0], 4), [1, 4, 0])
            self.assertEqual(d.stats()["prefetched"], 1)
            d = self.pipeline()
            self.assertEqual(d.propose([1], 4), [])
            self.assertEqual(d.stats()["prefetched"], 0)
            d = self.pipeline("hybrid")
            self.assertEqual(d.propose([1], 4), [1])
            self.assertIsNone(d.pending)

    def test_no_blocking_or_duplicate_send_when_behind(self):
        d = self.pipeline()
        sent = d.proc.stdin.write.call_count
        with patch("small.select.select", return_value=([], [], [])):
            self.assertEqual(d.propose([0], 8), [])
            d.ahead()
        self.assertEqual(d.stats()["not_ready"], 1)
        self.assertEqual(d.proc.stdin.write.call_count, sent)
        with patch("small.select.select", return_value=([1], [], [])):
            self.assertEqual(d.propose([0, 1], 7), [4])
            self.assertEqual(d.stats()["prefetched"], 1)

    def test_second_branch_requires_all_prior_accepted_ids(self):
        with patch("small.select.select", return_value=([1], [], [])):
            for history, expected in (([0, 1], [4, 0, 1]), ([1, 1], [])):
                d = self.pipeline("branch")
                d.pending = 5
                d.proc.stdout = io.BytesIO(b"258 1 258 .51 257 .7 | 257 .4 10 .8 258 .9 257 1\n")
                self.assertEqual(d.propose(history, 8), expected)
                self.assertEqual(d.stats()["second"], int(bool(expected)))
                d.ahead()
                self.assertTrue(d.proc.stdin.write.call_args.args[0].startswith(b"b7 " if expected else b"b4 "))


if __name__ == "__main__":
    unittest.main()

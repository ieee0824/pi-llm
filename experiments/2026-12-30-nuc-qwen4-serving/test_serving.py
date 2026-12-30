"""Offline tests for the final, non-selecting checks."""
import json
from pathlib import Path
import sys
import unittest
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import serving as s
from q8study import inputs_for, previous

CONFIGS = [s.BASE, ("j-tvfast", "proj4")]


class ServingTests(unittest.TestCase):
    def test_terminal_matches_independent_study_decisions(self):
        import terminal
        _, base = s.replay_h(s.Q8 / "results")
        _, final = s.replay_j(s.JOINT / "results", base)
        self.assertEqual(terminal.Q8_DEFAULT, base)
        self.assertEqual(terminal.JOINT_DEFAULT, final)

    def test_paired_order_and_header(self):
        for case in s.CASES:
            runs = list(s.schedule(case, CONFIGS))
            current = None
            for t in runs:
                if t.case == "prime":
                    self.assertEqual(t.cache, "cold")
                    self.assertEqual(t.turn, 0)
                    current = t.config
                else:
                    self.assertEqual(t.config, current)
                    self.assertEqual(t.cache, "hit")
            order = CONFIGS.copy()
            if case == s.LONG:
                order.reverse()
            self.assertEqual([t.config for t in runs if t.turn],
                             order + order[::-1] + order[::-1] + order)
            self.assertEqual(len(list(s.schedule(case, CONFIGS[:1]))), 6)

    def test_stop_included_in_gaps(self):
        self.assertAlmostEqual(s.intervals([1., 1.1, 1.2, 2.])["p95_ms"], 800)
        self.assertAlmostEqual(s.intervals([1., 1.1, 1.2, 2.])["step_ms"], 100)
        self.assertEqual(s.intervals(list(range(21)) + [30])["p95_ms"], 1000)
        with self.assertRaises(ValueError):
            s.intervals([1., 1.])

    def test_comparison_counts_ties_separately(self):
        for b, expected in (([9, 9, 9, 8], "supported"), ([7, 7, 8, 7], "slower"),
                            ([8, 8, 9, 9], "uncertain"), ([8.03]*4, "uncertain")):
            self.assertEqual(s.decision([8]*4, b)["result"], expected)

    def test_job_model_on_saved_requests(self):
        for folder in (s.Q8 / "results/input", s.Q8 / "results/kernel",
                       s.Q8.parent / "2026-12-30-nuc-qwen4-decode/results/check"):
            for row in map(json.loads, (folder / "runs.jsonl").read_text().splitlines()):
                if row["method"] not in ("pair4", "qkv4", "proj4"):
                    continue
                with patch.object(s.joint, "observe"):
                    row["avoided_jobs"] = 0
                    s.observed(None, row, True)
                    row["stats"]["jobs"] += 1
                    with self.assertRaisesRegex(ValueError, "unexpected total jobs"):
                        s.observed(None, row, True)

    def test_input_must_be_new(self):
        known = previous()
        fake = [{"case": s.CODE, "input": known["twice"]["input"]}]
        with self.assertRaisesRegex(ValueError, "duplicate"):
            inputs_for(known, [s.CODE], {s.CODE: (s.PROMPT, s.DIGEST)}, fake, limit=128)


if __name__ == "__main__":
    unittest.main()

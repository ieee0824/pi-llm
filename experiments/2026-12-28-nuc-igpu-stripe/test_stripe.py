"""Offline checks. No private files, devices or network listeners."""
import contextlib
import io
from pathlib import Path
import unittest
from unittest.mock import Mock

import budget
import test_board
import test_probe

HERE = Path(__file__).resolve().parent


class StripeTests(unittest.TestCase):
    def test_foreign_gpu_rejected(self):
        test_probe.replay((HERE/"vm10.log").read_text(), "vm", full=True)

    def test_archived_timings(self):
        log = io.StringIO()
        with contextlib.redirect_stdout(log):
            budget.initial()
        self.assertEqual(log.getvalue(), (HERE/"budget.log").read_text())

    def test_future_comparison(self):
        # Exercise the full call-count calculation with in-memory fake times.
        log = Mock()
        log.read_text.return_value = test_board.synthetic(stripe=True)
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            budget.followup(log)
        self.assertIn("n=2 calls=518", out.getvalue())
        self.assertIn("target_gap_ms=2413.018", out.getvalue())
        log.read_text.return_value = test_board.synthetic()
        with self.assertRaises(ValueError):
            budget.followup(log)
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            budget.followup(log, stripe=False)
        self.assertEqual(out.getvalue().count("weighted round="), 3)
        counts = [458, 518, 22, 34]
        solo = sum(c * 500000 * i for i, c in enumerate(counts, 1))
        fused = sum(c * t for c, t in zip(counts, [500000, 720000, 890000, 1100000]))
        self.assertIn(f"weighted speedup median={solo/fused:.4f}", out.getvalue())

    def test_empty_image(self):
        for stripe in (True, False):
            with self.assertRaisesRegex(ValueError, "unexpected EU programs"):
                budget.board.check_programs(b"", stripe)


if __name__ == "__main__":
    unittest.main()

"""Offline regression tests for timing selection and replayed correctness."""
import json
from pathlib import Path
import sys
import unittest

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from analyze_opt import arm, micro, report, select, tune, validate


class Analysis(unittest.TestCase):
    def setUp(self):
        self.doc = json.loads((HERE / "samples.json").read_text())
        self.runs = self.doc["runs"]
        self.winner = tune(self.runs)["selected"]

    def test_summary(self):
        self.assertEqual(report(self.doc), json.loads((HERE / "summary.json").read_text()))

    def test_missing_and_duplicate(self):
        rows = self.doc["micro"]
        for invalid in (rows[1:], rows + rows[:1]):
            with self.assertRaises(ValueError):
                micro(invalid)

    def test_cpu_state(self):
        arm(self.runs, "tune", 0, "3")[0]["restored"][0] += 1
        with self.assertRaisesRegex(ValueError, "CPU restore"):
            validate(self.runs)

    def test_slab_count(self):
        next(r for r in self.doc["micro"] if r["mode"] == 7)["jobs"] = 36
        with self.assertRaisesRegex(ValueError, "slab count"):
            micro(self.doc["micro"])

    def test_hidden_logits_or_routes(self):
        identity = arm(self.runs, "long-audit", 2, self.winner)[0]["identity"]
        for field in ("first", "logits", "routes"):
            old = identity[field]
            identity[field] = "0"*64
            with self.assertRaisesRegex(ValueError, "identity"):
                validate(self.runs)
            identity[field] = old

    def test_changed_top_two(self):
        arm(self.runs, "jp", 0, self.winner)[2]["identity"]["predictions"] = "0"*64
        with self.assertRaisesRegex(ValueError, "identity"):
            validate(self.runs)

    def test_q8_partition(self):
        arm(self.runs, "confirm", 0, self.winner)[0]["opt"][0] += 1
        with self.assertRaisesRegex(ValueError, "decode counters"):
            validate(self.runs)

    def test_session_reuse(self):
        arm(self.runs, "jp", 0, "0")[1]["skipped"] = 0
        with self.assertRaisesRegex(ValueError, "session reuse"):
            validate(self.runs)

    def test_extra_tiles(self):
        arm(self.runs, "jp", 2, self.winner)[1]["opt"][6] += 1
        with self.assertRaisesRegex(ValueError, "tile count"):
            validate(self.runs)

    def test_require_a_real_choice_and_two_wins(self):
        data = {m: [dict(ms=[100.0]*6) for _ in range(3)] for m in "01234567"}
        for row in data["7"]:
            row["ms"] = [90.0]*6  # only the first three groups span slabs
        data["1"][0]["ms"][3] = 80.
        for row in data["2"]:
            row["ms"][4] = 99.5
        for row in data["4"][:2]:
            row["ms"][5] = 99.
        self.assertEqual(select(data), "777004")


if __name__ == "__main__":
    unittest.main()

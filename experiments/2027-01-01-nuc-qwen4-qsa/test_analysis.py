"""Offline validation of the published QSA comparison and rejection cases."""
import json
from pathlib import Path
import sys
import unittest

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from analyze_qsa import analyze, micro


class AnalysisTests(unittest.TestCase):
    def setUp(self):
        self.doc = json.loads((HERE / "samples.json").read_text())

    def test_reproduce(self):
        self.assertEqual(analyze(self.doc), json.loads((HERE / "summary.json").read_text()))

    def test_micro_duplicates(self):
        rows = self.doc["micro"]
        with self.assertRaises(ValueError):
            micro(rows[:-1])
        with self.assertRaises(ValueError):
            micro(rows + rows[:1])

    def test_restore(self):
        self.doc["runs"]["parity-7"][1]["restored"][0] += 1
        with self.assertRaisesRegex(ValueError, "processor state"):
            analyze(self.doc)

    def test_changed_selection(self):
        self.doc["runs"]["heldout-7"][0]["identity"]["routes"] = "0"*64
        with self.assertRaisesRegex(ValueError, "identity"):
            analyze(self.doc)

    def test_changed_logits(self):
        self.doc["runs"]["parity-7"][1]["identity"]["logits"] = "0"*64
        with self.assertRaisesRegex(ValueError, "identity"):
            analyze(self.doc)

    def test_changed_predictions(self):
        self.doc["runs"]["timing-7"][2]["identity"]["predictions"] = "0"*64
        with self.assertRaisesRegex(ValueError, "identity"):
            analyze(self.doc)

    def test_changed_skip(self):
        self.doc["runs"]["timing-0"][1]["skipped"] = 0
        with self.assertRaisesRegex(ValueError, "history"):
            analyze(self.doc)

    def test_double_count(self):
        row = self.doc["runs"]["timing-7"][2]
        row["qsa"][2] = row["phase"][3]
        with self.assertRaisesRegex(ValueError, "interval overlap"):
            analyze(self.doc)


if __name__ == "__main__":
    unittest.main()

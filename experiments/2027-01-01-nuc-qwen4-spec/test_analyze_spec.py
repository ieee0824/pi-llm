"""Replay the real fixture logs without launching a model or opening a socket."""
import json
from pathlib import Path
import sys
import unittest

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import analyze_spec as spec


class SpecReplay(unittest.TestCase):
    def setUp(self):
        self.data = json.loads((HERE / "samples.json").read_text())

    def test_published(self):
        self.assertEqual(spec.analyze(self.data), json.loads((HERE / "summary.json").read_text()))

    def test_reject_incomplete_or_different_response(self):
        run = self.data["runs"]["jp-t1"]
        for field in ("predictions", "logits", "routes"):
            ident = run["also_audit"]["rows"][-1]["identity"]
            old = ident[field]
            ident[field] = "changed"
            with self.subTest(field=field), self.assertRaisesRegex(ValueError, "response"):
                spec.analyze(self.data)
            ident[field] = old
        run["rows"].pop()
        with self.assertRaisesRegex(ValueError, "order"):
            spec.analyze(self.data)

    def test_count_rejected_positions_and_require_cpu_restore(self):
        run = self.data["runs"]["edit-t1"]
        row = run["rows"][5]
        self.assertGreater(row["discarded"], 0)
        row["evaluated"] -= row["discarded"]
        with self.assertRaisesRegex(ValueError, "work"):
            spec.analyze(self.data)
        row["evaluated"] += row["discarded"]
        row["restored"][0] -= 1
        with self.assertRaisesRegex(ValueError, "CPU state"):
            spec.analyze(self.data)


if __name__ == "__main__":
    unittest.main()

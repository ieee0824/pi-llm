"""Negative controls for the saved measurements. Offline, no live client."""
from contextlib import redirect_stdout
from io import StringIO
from pathlib import Path
import sys
import unittest

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import report_index as report


class Controls(unittest.TestCase):
    def test_old_guest_cannot_pass_as_new(self):
        rows = report.read(report.PREV / "board.json")["boundary"]["rows"]
        self.assertGreater(report.boundary(rows, False)["cross"][0], 30)
        with self.assertRaisesRegex(ValueError, "cache behavior"):
            report.boundary(rows, True)

    def test_mismatched_repeated_answers(self):
        rows = report.read(report.PREV / "board.json")["boundary"]["rows"]
        rows[4]["top2_hash"] = rows[0]["top2_hash"]
        with self.assertRaisesRegex(ValueError, "different answer"):
            report.boundary(rows, False)

    def test_wrong_cpu_state(self):
        rows = report.read(report.PREV / "board.json")["boundary"]["rows"]
        rows[3]["stats"]["restored"][0] += 1
        with self.assertRaisesRegex(ValueError, "CPU state"):
            report.boundary(rows, False)


class IndexMeasurements(unittest.TestCase):
    def setUp(self):
        self.data = report.read(HERE / "board.json")

    def test_complete(self):
        with redirect_stdout(StringIO()):
            report.report(self.data)

    def test_real_selection_required(self):
        self.data["after"]["rows"][-2]["qsa"] = [0, 0, 0, 0]
        with self.assertRaisesRegex(ValueError, "QSA"):
            report.series(self.data["after"], True)

    def test_all_vocabulary_and_routes(self):
        row = self.data["after"]["rows"][-2]
        for name in ("first", "logits", "routes"):
            old = row["identity"][name]
            row["identity"][name] = "0"*64
            with self.subTest(name=name), redirect_stdout(StringIO()), self.assertRaises(ValueError):
                report.compare(self.data["before"], self.data["after"])
            row["identity"][name] = old

    def test_scopes_do_not_share_private_state(self):
        self.data["sse_after"][2].update(receipt="hit", skipped=2032)
        with redirect_stdout(StringIO()), self.assertRaisesRegex(ValueError, "cross-session"):
            report.sse(self.data["sse_before"], self.data["sse_after"])

    def test_draft_was_exercised(self):
        self.data["sse_after"][1].update(proposed=0, accepted=0)
        with redirect_stdout(StringIO()), self.assertRaisesRegex(ValueError, "SSE sample"):
            report.sse(self.data["sse_before"], self.data["sse_after"])

    def test_consistent_but_changed_guide_scores(self):
        for row in self.data["guide"]["rows"]:
            if row["case"] == "long":
                row["identity"]["logits"] = "0"*64
        with self.assertRaisesRegex(ValueError, "differs from input2"):
            report.public_guide(self.data["guide"])

    def test_public_mismatch_must_stay_cold(self):
        self.data["guide"]["rows"][10].update(reason="guide", skipped=256)
        with self.assertRaisesRegex(ValueError, "guide hit"):
            report.public_guide(self.data["guide"])

    def test_no_fixed_prefix_for_standalone_long_request(self):
        self.data["standalone"][-1]["skipped"] = 16
        with self.assertRaisesRegex(ValueError, "standalone control"):
            report.standalone(self.data["standalone"], self.data["before"]["rows"][2])


if __name__ == "__main__":
    unittest.main()

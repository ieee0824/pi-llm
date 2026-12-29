"""Cross-connection checks, including deliberate transcript corruptions."""
from contextlib import redirect_stdout
import copy
import io
import json
from pathlib import Path
import sys
import unittest

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from audit import audit, compare_reference, cross
from analyze import read_stage
from results import render


class Tests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.path = HERE / "preliminary"
        cls.rows, _ = read_stage(cls.path / "check", "check")
        cls.checks = json.loads((cls.path / "ref-check/result.json").read_text())

    def test_whole_preliminary(self):
        data = audit(self.path, "check", None)
        self.assertEqual(data["mac_predictions"], 24)
        self.assertEqual(data["totals"]["audited_positions"], 298)
        self.assertEqual(data["totals"]["audited_predictions"], 72)

    def test_render_verified_stage_directories(self):
        out = io.StringIO()
        with redirect_stdout(out):
            render(HERE / "results", "panels", None, True, self.path)
        text = out.getvalue()
        self.assertIn("134 試行", text)
        self.assertIn("## 256位置での注意の比較", text)
        self.assertIn("## 重みの配置", text)
        self.assertIn("| experts-4 → pall-4 |", text)
        self.assertNotIn("## 活性化関数", text)

    def test_independent_digests(self):
        for field in ("routes", "logits"):
            by_case, details = {}, set()
            cross(self.rows, by_case, details)
            altered = copy.deepcopy(self.rows[-1])
            altered["stats"][field] = "a" * 64
            with self.assertRaisesRegex(ValueError, field):
                cross([altered], by_case, details)

    def test_audit_is_mandatory_per_case_mode_and_width(self):
        by_case, details = {}, set()
        cross(self.rows, by_case, details)
        timed = dict(self.rows[-1], audit=False, iteration=1)
        cross([timed], by_case, details)
        for field, value in (("case", "holdout"), ("width", 2), ("mode", "rows")):
            with self.assertRaisesRegex(ValueError, "missing audit"):
                cross([{**timed, field:value}], by_case, details)
        with self.assertRaisesRegex(ValueError, "tokens"):
            cross([{**timed, "tokens":timed["tokens"][:-1]}], by_case, details)

    def test_check_real_reference_and_not_just_success_flags(self):
        self.assertEqual(compare_reference(self.rows, self.checks), 24)
        for field in ("tokens", "logits", "sha256", "input", "limit"):
            changed = copy.deepcopy(self.checks)
            changed["twice"]["reference"][field] = None
            with self.assertRaises(ValueError):
                compare_reference(self.rows, changed)
        with self.assertRaisesRegex(ValueError, "reference"):
            compare_reference(self.rows, {"twice": self.checks["twice"]})


if __name__ == "__main__":
    unittest.main()

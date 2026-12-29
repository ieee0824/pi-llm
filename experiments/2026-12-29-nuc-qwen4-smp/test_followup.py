"""Offline tests of the F and G decision boundaries and consistency checks."""
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import followup as study


class Decisions(unittest.TestCase):
    def test_switch_needs_the_final_offer_and_exactly_one_bye(self):
        first = ["BYE", "EFI offer 1", "EFI VERIFIED 1"]
        second = ["EFI offer 2", "EFI VERIFIED 2"]
        tail = ["DETACHED", "Q4_SWITCH_OK elapsed_after_bye_s=11.8"]
        self.assertEqual(study.validate_handoff(first + tail), 1)
        self.assertEqual(study.validate_handoff(first + second + tail), 2)
        missing = first[:-1] + ["EFI transfer interrupted EOFError"]
        self.assertEqual(study.validate_handoff(missing + second + tail), 2)
        for bad in (missing, first + second[:-1], ["BYE"] + first, first[::-1], first[1:]):
            with self.assertRaises(ValueError):
                study.validate_handoff(bad + tail)

    def test_three_seed_cases_must_each_pass(self):
        for key in ("twice", "week", "area"):
            trial = {k: dict(improvement_pct=2.0, wins=3) for k in ("twice", "week", "area")}
            self.assertEqual(study.adopt_seed(trial), "sfast")
            trial[key] = dict(improvement_pct=2.1, wins=2)
            self.assertEqual(study.adopt_seed(trial), "pfast")
            trial[key] = dict(improvement_pct=1.999, wins=4)
            self.assertEqual(study.adopt_seed(trial), "pfast")
            trial.pop(key)
            with self.assertRaises(ValueError):
                study.adopt_seed(trial)

    def test_prefix_criteria_differ_for_development(self):
        for key in ("twice", "currency", "square"):
            trial = {k: dict(improvement_pct=30 if k == "twice" else 20)
                     for k in ("twice", "currency", "square")}
            self.assertTrue(study.adopt_prefix(trial))
            trial[key]["improvement_pct"] -= 0.1
            self.assertFalse(study.adopt_prefix(trial))
            trial.pop(key)
            with self.assertRaises(ValueError):
                study.adopt_prefix(trial)

    def test_distinct_input_required_even_with_different_case_name(self):
        old = {"previous": {"input": [1, 2]}}
        rows = [dict(case=k, input=[i, 2], audit=True) for i, k in enumerate(("a", "b"), 2)]
        study.unique_cases(old, rows, ("a", "b"))
        for new in ([1, 2], [2, 2]):
            rows[1]["input"] = new
            with self.assertRaisesRegex(ValueError, "repeated held-out"):
                study.unique_cases(old, rows, ("a", "b"))


if __name__ == "__main__":
    unittest.main()

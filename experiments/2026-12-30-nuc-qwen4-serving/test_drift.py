"""Differentiate a historical disagreement from a new NUC regression."""
from copy import deepcopy
import json
from pathlib import Path
import struct
import sys
import unittest

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import drift


class DriftTests(unittest.TestCase):
    def test_signed_zero_and_peak_are_not_lost(self):
        x = struct.pack("<fff", 0., 1., 2.)
        y = struct.pack("<fff", -0., 2., -4.)
        self.assertIsNone(drift.differences(x, x))
        delta = drift.differences(x, y)
        self.assertEqual(delta["count"], 3)
        self.assertEqual(delta["max_abs"], 6.)
        self.assertEqual(delta["samples"][0], [0, "00000000", "80000000"])
        self.assertEqual(delta["samples"][1][0], 2)
        with self.assertRaises(ValueError):
            drift.differences(x, y[:-1])
        with self.assertRaises(ValueError):
            drift.differences(x, struct.pack("<fff", 1., float("inf"), 2.))

    def test_expected_disagreement_is_not_a_pass(self):
        path = HERE / "results"
        base = drift.diagnose.verify_control(path)
        mac = json.loads((path / "diagnose/mac-discrepancy.json").read_text())
        self.assertEqual(drift.expected_disagreement(base, mac), [115])
        with self.assertRaisesRegex(ValueError, "prediction discrepancy"):
            drift.diagnose.match(base, mac)
        for case in ("id", "more", "less", "first", "digest", "same"):
            with self.subTest(case=case):
                other = deepcopy(mac)
                if case == "id":
                    other["tokens"][39][1] += 1
                elif case == "more":
                    other["tokens"][1][3] = "40400000"
                elif case == "less":
                    other["tokens"][39] = base["tokens"][39]
                elif case == "first":
                    other["sha256"] = "0"*64
                elif case == "digest":
                    other["rust"] = "0"*64
                else:
                    other["logits"] = other["rust"]
                with self.assertRaises(ValueError):
                    drift.expected_disagreement(base, other)


if __name__ == "__main__":
    unittest.main()

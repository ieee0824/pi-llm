"""A recorded Mac discrepancy must never be promoted to a pass."""
from copy import deepcopy
import json
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import unittest

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import platform_evidence as e
from platform_control import c, failed_reference

ROOT = HERE / "results"


class PlatformTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.folder = ROOT / "platform"
        cls.audit = next(row for row in map(json.loads, (cls.folder/"runs.jsonl").read_text().splitlines())
                         if row["audit"] and row["case"] == "platform")
        cls.failed = failed_reference(cls.folder, cls.audit)

    def test_the_literal_discrepancy_is_recognized(self):
        a, b = self.audit, self.failed
        self.assertEqual(a["tokens"][3][:2], b["tokens"][3][:2])
        self.assertNotEqual(a["tokens"][3], b["tokens"][3])
        with self.assertRaises(ValueError):
            e.pc.match(a, b)

    def test_other_changes_and_fabricated_passes_are_rejected(self):
        altered = deepcopy(self.audit)
        altered["tokens"][8][0] += 1
        with self.assertRaises(ValueError):
            failed_reference(self.folder, altered)
        with TemporaryDirectory() as tmp:
            path = Path(tmp)
            (path/"reference-failed.json").write_text(json.dumps({"platform": self.failed}))
            failed_reference(path, self.audit)
            for file in ("reference.json", "summary.json"):
                marker = path/file
                marker.write_text("{}")
                with self.assertRaises(ValueError):
                    failed_reference(path, self.audit)
                marker.unlink()

    def test_failed_reference_takes_priority_over_timing(self):
        results = {k: {"comparison":{"result":"supported"}} for k in c.HELD}
        results["platform"]["reference"] = "failed"
        self.assertEqual(c.verdict(results), "uncertain")

    def test_quantized_bytes_observe_ties_to_even(self):
        x = [127., 1.5, -1.5, 2.5, -2.5, 3.5, -3.5, 0.] + [0.]*24
        self.assertEqual(e.block(x)["prepared"][2:10], bytes((127, 2, 254, 2, 254, 4, 252, 0)))
        self.assertEqual(e.block([0.]*32)["prepared"], bytes(34))
        with self.assertRaises(ValueError):
            e.block(x[:-1])

    def test_partial_reproduction_does_not_explain_the_difference(self):
        data = ROOT/"diagnose"
        base, mac, trace, head = (json.loads((data/name).read_text()) for name in
                                  ("base.json", "differences.json", "trace.json", "head.json"))
        e.evidence(base, self.failed, mac, trace, head)
        for section, key, bad in [(mac, "differences", mac["differences"]*2),
                                  (trace, "affected", {"hc_gate": 1}),
                                  (head, "matched_inputs", [2047, 2048]),
                                  (head, "matched_scores", [248320, 248319]),
                                  (head, "changed_bytes", [])]:
            with self.subTest(key=key), self.assertRaises(ValueError):
                e.evidence(*(dict(s, **{key: bad}) if s is section else s
                             for s in (base, self.failed, mac, trace, head)))


if __name__ == "__main__":
    unittest.main()

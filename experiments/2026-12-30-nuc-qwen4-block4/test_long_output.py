"""Do not convert the known cross-runtime difference into a reference pass."""
import json
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import long_output as study
from blocks import B, P, Q, S
import q8study
from test_q8 import trials


class LongOutputTests(unittest.TestCase):
    def test_regression_and_new_cases_have_separate_plans(self):
        for target in (P, S, Q, B):
            old = list(study.schedule(study.OLD, target))
            self.assertEqual(len(old), 6)
            self.assertTrue(all(t.spec[3] for t in old))
            self.assertEqual([t.config for t in old[1::2]],
                             [study.BASE, target, ("j-tvfast", target[1])])
            new = list(study.schedule(study.NEW, target))
            self.assertEqual(len(new), 18)
            timed = [t for t in new if t.turn]
            self.assertTrue(all(t.case == study.NEW and t.cache == "hit" for t in timed))
            self.assertEqual([t.config for t in timed], [study.BASE, target, target, study.BASE,
                                                         target, study.BASE, study.BASE, target])

    def test_control_cannot_mask_a_new_case(self):
        anchor = study.diagnose.verify_control(study.SERVING / "results")
        with self.assertRaisesRegex(ValueError, "unexpected regression control"):
            study.execute(None, list(study.schedule(study.NEW, B)), (study.NEW,), study.HELD,
                          False, False, False, None, control=anchor)
        with self.assertRaisesRegex(ValueError, "unexpected regression control"):
            study.execute(None, list(study.schedule(study.OLD, B)), (), {}, False, False,
                          False, None, control={**anchor, "audit": False})

    def test_mac_error_preserved_and_raised(self):
        row = study.diagnose.verify_control(study.SERVING / "results")
        answer = {k:row[k] for k in ("revision", "case", "input", "limit", "tokens", "eog", "sha256")}
        answer["logits"] = "0" * 64
        with TemporaryDirectory() as tmp, patch.object(q8study, "DISK") as disk, \
                patch.object(q8study, "CACHE") as cache, patch.object(q8study, "reference",
                                                                       return_value=answer):
            cache.stat.return_value.st_dev = disk.stat.return_value.st_dev
            with self.assertRaisesRegex(ValueError, "Mac full scores"):
                q8study.compare_mac([row], [study.OLD], Path(tmp), "unused", False)
            self.assertFalse((Path(tmp) / "reference.json").exists())
            saved = json.loads((Path(tmp) / "reference-failed.json").read_text())
            self.assertEqual(saved, {study.OLD: answer})

    def test_joint_projection_never_reuses_a_batched_gate(self):
        r = dict(input=[0]*40, skipped=16, tokens=[0]*17, mode="j-tvfast", twos=1, fours=5)
        for method in ("share4", "both4"):
            slots, jobs = study.joint.counts(dict(r, method=method))
            self.assertEqual(slots, [302*40+17-40-60*18, 40+50*18, 40+60*18])
            self.assertEqual(jobs, 2*40+70*18)
        self.assertEqual(study.joint.counts(dict(r, method="quad4")),
                         study.joint.counts(dict(r, method="proj4")))

    def test_decision_requires_both_improvements_and_enough_tokens(self):
        a, b = trials(), trials(first=1.95, rate=10.25)
        self.assertEqual(study.decision(a, b, 64)["result"], "supported")
        self.assertEqual(study.decision(b, a, 64)["result"], "slower")
        self.assertEqual(study.decision(a, b, 63)["result"], "uncertain")
        self.assertEqual(study.decision(a, trials(rate=11), 128)["result"], "uncertain")
        self.assertEqual(study.decision(a, b[:2] + a[2:], 128)["result"], "uncertain")


if __name__ == "__main__":
    unittest.main()

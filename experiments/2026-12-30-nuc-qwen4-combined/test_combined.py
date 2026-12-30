"""Timing and baseline checks that do not need an attached NUC."""
import json
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import combined as c

A, B = c.BASE, ("kp-tvfast", "mix4")


def rounds(first, tail, speed=8.):
    return [dict(first_s=first, after_first_s=t, total_s=first+t, all_q8_ms=1.,
                 all_model_ms=3., all_prep_ms=.1, tail_q8_ms=2.,
                 predictions_per_s=speed, tps=speed) for t in tail]


class Combined(unittest.TestCase):
    def test_pairing_and_prefix_refresh(self):
        for case in c.STAGES:
            trials = list(c.schedule(case, B))
            self.assertEqual(len(trials), 18)
            first = [B, A] if case == "platform" else [A, B]
            self.assertEqual([t.config for t in trials if t.turn],
                             first + first[::-1]*2 + first)
            ready = None
            anchors = []
            for t in trials:
                if t.case == "prime":
                    self.assertTrue(t.spec[3])
                    self.assertEqual(t.cache, "cold")
                    ready = t.config
                else:
                    self.assertEqual((t.cache, t.config, t.case), ("hit", ready, case))
                    if not t.turn:
                        anchors.append(t.config)
            self.assertEqual(anchors, first)
        for bad in (A, ("j-tvfast", "both4"), ("tvfast", "other")):
            with self.assertRaises(ValueError):
                list(c.schedule(c.LONG, bad))

    def test_signed_savings_and_regression_rules(self):
        a = rounds(10., [10.]*4)
        b = rounds(8., [11., 12.4, 9., 11.])
        r = c.assess(a, b)
        self.assertEqual(r["result"], "supported")
        self.assertEqual(r["values"]["total_s"]["wins"], 3)
        self.assertLess(r["saved_s"]["total_s"]["min"], 0)
        self.assertEqual(r["saved_s"]["after_first_s"]["median"], -1.)
        self.assertEqual(c.assess(b, a)["result"], "slower")
        for alt in (rounds(11., [1.]*4), rounds(9., [1.]*4, 7.),
                    rounds(9., [1.]*4, None), rounds(9., [1., 1., 14., 14.])):
            self.assertEqual(c.assess(a, alt)["result"], "uncertain")
        with self.assertRaises(ValueError):
            c.assess(a, b[:3])

    def test_stress_repeat_never_selects_the_verdict(self):
        results = {key:dict(comparison=dict(result="supported")) for key in c.HELD}
        results[c.LONG] = dict(comparison=dict(result="slower"))
        self.assertEqual(c.verdict(results), "supported")
        results["platform"]["comparison"]["result"] = "slower"
        self.assertEqual(c.verdict(results), "uncertain")

    def test_baseline_submits_no_hc_or_expert_batches(self):
        rows = c.long_output.SERVING / "results" / c.LONG / "runs.jsonl"
        item = next(r for r in map(json.loads, rows.read_text().splitlines())
                    if r["case"] == c.LONG and not r["audit"] and r["mode"] == A[0])
        q = Mock()
        q.ask.side_effect = ["Q4 JOINT LAST " + " ".join(map(str, item["joint"])),
                             "Q4 EXPERT LAST 0 0 0", "Q4 MIXER LAST 0 0 0 0"]*2
        c.observe(q, item, False)
        self.assertEqual(item["expert"], [0]*3)
        self.assertEqual(item["mixer"], [0]*4)
        item["expert"][1] = 1
        with self.assertRaises(ValueError):
            c.observe(q, item, True)

    def test_independent_timing_reduction_of_previous_boundary_records(self):
        path = c.long_output.SERVING / "results" / c.LONG
        rows = list(map(json.loads, (path / "runs.jsonl").read_text().splitlines()))
        candidate = ("tvfast", "proj4")
        data = c.summarize(rows, {}, c.LONG, candidate)
        self.assertEqual(data["predictions"], 17)
        self.assertEqual(data["visible"], 16)
        self.assertEqual(data["comparison"]["result"], "supported")
        self.assertGreater(data["comparison"]["saved_s"]["first_s"]["min"], 20.)
        with self.assertRaises(ValueError):
            c.summarize(rows[:-1], {}, c.LONG, candidate)


if __name__ == "__main__":
    unittest.main()

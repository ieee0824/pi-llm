"""Offline checks of the factorial and independent confirmation protocol."""
from collections import Counter
from pathlib import Path
import sys
import unittest

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import blocks
from blocks import CONFIGS, P, S, Q, B, HELD, Trial, block_probe
from q8study import inputs_for, previous, read_rows


def samples(ttft, speed=8., q8=None):
    return [dict(first_s=t, tps=speed, all_q8_ms=t if q8 is None else q8,
                 predictions_per_s=speed, tail_q8_ms=1., all_model_ms=t, total_s=t+2, all_prep_ms=.1)
            for t in ttft]


class PlanTests(unittest.TestCase):
    def test_crossover(self):
        trials = list(blocks.schedule("develop"))
        self.assertEqual([r.config for r in trials[:4]], list(CONFIGS))
        self.assertTrue(all(r.spec[3] for r in trials[:4]))
        timed = trials[4:]
        self.assertEqual(len(timed), 16)
        for i in range(4):
            self.assertEqual(Counter(t.config for t in timed[i::4]), Counter(CONFIGS))
            self.assertEqual(Counter(t.config for t in timed[4*i:4*i+4]), Counter(CONFIGS))
        self.assertEqual(Counter(t.turn for t in timed), {i:4 for i in range(1, 5)})
        self.assertTrue(all(t.cache == "off" for t in trials))

    def test_edge_includes_both_boundaries_and_long_case(self):
        with self.assertRaises(ValueError):
            list(blocks.schedule("edge", P))
        known = previous()
        trials = list(blocks.schedule("edge", B))
        self.assertEqual(len(trials), 26)
        for t in trials:
            self.assertTrue(t.spec[3])
            self.assertIn(t.case, known)
            self.assertEqual(t.cache, "off")
        self.assertEqual([t.config for t in trials if t.case == "long2032"], [P, B])

    def test_adoption_needs_both_held_questions_and_preselection(self):
        a = samples([10]*4)
        candidate = samples([9, 9.5, 9, 10.1])
        late = samples([10, 9, 11, 9])
        dev = blocks.select({P:a, S:candidate, Q:late, B:samples([7]*4, 7.8)})
        self.assertEqual(dev["candidate"], S)
        self.assertTrue(dev["qualified"])
        self.assertFalse(blocks.assess(a, late)["passed"])
        self.assertFalse(blocks.assess(a, samples([9]*4, q8=10))["passed"])
        tests = {key:{P:a, S:candidate} for key in HELD}
        self.assertEqual(blocks.decision(tests, dev)["selected"], S)
        self.assertEqual(blocks.decision(tests, dict(dev, qualified=False))["selected"], P)
        tests["midpoint"] = {P:a, S:late}
        self.assertEqual(blocks.decision(tests, dev)["selected"], P)
        self.assertFalse(blocks.select({c:a for c in CONFIGS})["qualified"])
        self.assertEqual(blocks.select({c:a for c in CONFIGS})["candidate"], S)

    def test_no_held_example_leaks_into_development(self):
        digests = {p[1] for p in HELD.values()}
        self.assertEqual(len(digests), 2)
        self.assertNotIn(blocks.serving.DIGEST, digests)
        self.assertFalse(digests.intersection(
            r[1] for r in (*blocks.serving.HELD.values(), *blocks.joint.HELD.values())))
        known = previous()
        with self.assertRaises(ValueError):
            inputs_for(known, ["boxes"], HELD, [{"case":"boxes", "input":known["twice"]["input"]}])

    def test_warm_checkpoint_matches_method_on_both_questions(self):
        previous_config = None
        plan = list(blocks.schedule("confirm", S))
        self.assertEqual(len(plan), 36)
        for t in plan:
            if t.cache == "cold":
                self.assertEqual(t, Trial("prime", t.config, 0, "cold"))
                previous_config = t.config
            else:
                self.assertEqual(t.cache, "hit")
                self.assertEqual(t.config, previous_config)
        for idx, case in enumerate(HELD):
            order = [t.config for t in plan if t.case == case and t.turn]
            expected = [P, S, S, P, S, P, P, S]
            self.assertEqual(order, expected if not idx else [S if v == P else P for v in expected])

    def test_micro_accounting(self):
        self.assertEqual(block_probe.accounting(False), (2112, 7, [21]*4, [40, 18, 18, 18]))
        self.assertEqual(block_probe.accounting(True), (884736, 56, [6912]*4, [6688, 6528, 6528, 6528]))

    def test_job_count_matches_all_existing_projections(self):
        rows = read_rows(blocks.Q8 / "results/input")
        checked = 0
        for r in rows:
            if (r["mode"], r["method"]) != P:
                continue
            jobs = r["stats"]["jobs"]
            for config in CONFIGS:
                extra = 120*(r["twos"]+3*r["fours"]) if config in (S, B) else 0
                self.assertEqual(blocks.expected_jobs(dict(r, method=config[1])), jobs - extra)
            checked += 1
        self.assertEqual(checked, 5)


if __name__ == "__main__":
    unittest.main()

"""Check independent selection, assignment, exact traces and replay offline."""
from collections import Counter
from pathlib import Path
import sys
import unittest

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import experts as e
from q8study import inputs_for, previous, sizes

ALL = e.arms("both4", "supported")
BASE, V, G, P, GV, PV = ALL


def samples(t=10., m=3., speed=8.):
    return [dict(first_s=t, expert_ms=m, tps=speed, all_q8_ms=2., predictions_per_s=speed,
                 tail_q8_ms=1., all_model_ms=8., total_s=t+2, all_prep_ms=.1) for _ in range(6)]


class Experiment(unittest.TestCase):
    def test_gate_and_orders(self):
        for method in ("share4", "both4", "quad4", "proj4"):
            for evidence in ("supported", "uncertain", "rejected"):
                configs = e.arms(method, evidence)
                k = 6 if method in ("share4", "both4") and evidence == "supported" else 2
                self.assertEqual(len(configs), k)
                rows = list(e.schedule("develop", configs))
                self.assertEqual([r.config for r in rows[:k] if r.spec[3]], list(configs))
                timed = rows[k:]
                self.assertEqual(len(timed), 6*k)
                for i in range(k):
                    self.assertEqual(Counter(r.config for r in timed[i::k]),
                                     Counter({c: 6//k for c in configs}))
                for i in range(6):
                    self.assertEqual({r.config for r in timed if r.turn == i+1}, set(configs))
        seq = list(e.schedule("develop", ALL))[6:12]
        self.assertEqual([t.config for t in seq], [BASE, V, PV, G, GV, P])

    def test_confirmation(self):
        ready = None
        trials = list(e.schedule("confirm", ALL, PV))
        for t in trials:
            if t.case == "prime":
                self.assertEqual((t.turn, t.cache), (0, "cold"))
                ready = t.config
            else:
                self.assertEqual((ready, t.cache), (t.config, "hit"))
        for i, key in enumerate(e.HELD):
            rows = [r for r in trials if r.case == key]
            self.assertTrue(rows[0].spec[3] and rows[1].spec[3])
            self.assertEqual([r.config for r in rows[2::2]], ([BASE, PV] if i == 0 else [PV, BASE])*3)
            self.assertEqual(Counter(r.config for r in rows), {BASE: 7, PV: 7})
        edge = list(e.schedule("edge", ALL, P))
        self.assertEqual([t.case for t in edge], [*e.blocks.EDGES, "long2032"])
        self.assertTrue(all(t.spec[3] and t.config == P for t in edge))

    def test_selection_requires_independent_speedups_and_expert_time(self):
        a = samples()
        b = samples(9.9, 2.9)
        values = dict.fromkeys(ALL, a)
        values.update({P:b, V:samples(9.6, 2.6, 7.9), G:samples(9, 3.), GV:b})
        dev = e.select(values, ALL)
        self.assertEqual(dev["candidate"], P)
        self.assertTrue(dev["qualified"])
        self.assertEqual(len(dev["effects"]), 7)
        held = {key:{BASE:a, P:b} for key in e.HELD}
        self.assertEqual(e.decision(held, BASE, dev)["selected"], P)
        held["pencils"][P] = b[:3]+a[3:]
        self.assertEqual(e.decision(held, BASE, dev)["selected"], BASE)
        self.assertTrue(e.assess(b, a)["slower"])
        nope = e.select({BASE:a, V:a}, (BASE, V))
        self.assertFalse(nope["qualified"])
        self.assertEqual(e.decision({k:{BASE:a, V:b} for k in e.HELD}, BASE, nope)["selected"], BASE)

    def test_route_accounting(self):
        n, m = sizes("pair4", 40, 0)
        row = dict(mode=PV[0], method="both4", case="twice", input=range(40), tokens=range(17),
                   skipped=0, twos=n, fours=m)
        old = e.blocks.expected_jobs(dict(row, mode="tvfast"))
        row["stats"] = dict(jobs=old - (1520-400))
        e.verify_counts(row, [400, 1520, 3304])
        for bad in ([400, 1520, 3303], [401, 1520, 3304], [400, 1521, 3304]):
            with self.assertRaises(ValueError):
                e.verify_counts(row, bad)
        row["mode"] = V[0]
        with self.assertRaises(ValueError):
            e.verify_counts(row, [0, 0, 0])
        row["stats"]["jobs"] = old
        e.verify_counts(row, [0, 0, 0])


if __name__ == "__main__":
    unittest.main()

"""Offline checks for grouped-job accounting, order and independent confirmation."""
from pathlib import Path
import sys
import unittest
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from joint import HELD, arms, check_jobs, comparison, contrasts, counts, decide, observe, plan
from test_q8 import sample

BASE = ("tvfast", "proj4")
CONFIGS = arms(BASE)


def case(q8, **kw):
    return [sample(q8, **kw) for _ in range(6)]


def request(mode, method="proj4"):
    return dict(mode=mode, method=method, input=[1]*40, skipped=16, tokens=[1]*17,
                case="twice", twos=1, fours=5, stats=dict(jobs=100000))


class JointTests(unittest.TestCase):
    def test_six_permutations(self):
        trials = list(plan(CONFIGS, ()))
        self.assertEqual(len(trials), 21)
        orders = {tuple(t.config for t in trials if t.turn == i) for i in range(1, 7)}
        self.assertEqual(len(orders), 6)
        for order in orders:
            self.assertEqual(set(order), set(CONFIGS))
            self.assertIn(tuple(reversed(order)), orders)

    def test_confirm_prime_precedes_each_change(self):
        previous = None
        seen = set()
        for trial in plan(CONFIGS[:2], tuple(HELD)):
            if trial.cache == "cold":
                self.assertEqual(trial.case, "prime")
                previous = trial.config
            else:
                self.assertEqual(previous, trial.config)
                self.assertNotIn(trial, seen)
                seen.add(trial)
        self.assertEqual(len(seen), 28)

    def test_motion_in_one_position_and_existing_qkv_coverage(self):
        r = request("j-tvfast")
        # 40 actual positions. Only 18 use a single QKV projection, since
        # 22 of the 24 uncached input positions are already paired.
        regular, jobs = counts(r)
        self.assertEqual(regular, [302*40+17-(41*40+20*18), 41*40+10*18, 41*40+20*18])
        self.assertEqual(jobs, 42*40+30*18)
        self.assertEqual(counts(request("r-tvfast")), (regular, 0))
        self.assertEqual(counts(request("tvfast")), ([302*40+17, 0, 0], 0))
        both, saved = counts(request("j-tvfast", "pair4"))
        self.assertEqual(both[2], 61 * 40)
        self.assertEqual(saved, 72 * 40)

    def test_bad_counts_and_work_never_accepted(self):
        row = request("j-tvfast")
        q = type("Q", (), {"ask": lambda self, cmd: "Q4 JOINT LAST 1 2 3"})()
        with self.assertRaises(ValueError):
            observe(q, row, False)
        a = dict(request("tvfast"), avoided_jobs=0)
        b = dict(row, avoided_jobs=counts(row)[1])
        with self.assertRaises(ValueError):
            check_jobs([a, b])
        b["stats"]["jobs"] -= b["avoided_jobs"]
        check_jobs([a, b])

    def test_in_round_contrasts_use_the_matching_predecessor(self):
        a, r, j = CONFIGS
        def sample(x):
            return dict(tail_prep_ms=x/2, tail_q8_ex_prep_ms=x/2, tail_q8_ms=x,
                        tps=20-x, first_s=x/10)
        groups = {"twice": {a: list(map(sample, [6, 7, 7, 9, 10, 11])),
                            r: list(map(sample, [8, 8, 9, 6, 7, 8])),
                            j: list(map(sample, [6, 6, 7, 4, 5, 6]))}}
        first, last = contrasts(groups, CONFIGS).values()
        self.assertEqual(first["tail_q8_ms"], dict(median=1, low=-2, high=3, wins=3))
        self.assertEqual(last["tail_q8_ms"], dict(median=2, low=2, high=2, wins=6))
        self.assertEqual(last["tps"], last["tail_q8_ms"])
        groups["twice"][a].pop()
        with self.assertRaisesRegex(ValueError, "missing timed pair"):
            contrasts(groups, CONFIGS)

    def test_margins_and_separate_validation(self):
        self.assertTrue(comparison(case(100), case(99))["passed"])
        for invalid in (case(99.9), case(99, first=2.03), case(98, rate=9.94),
                        case(98, tail=1), case(98)[:3] + case(100)[3:]):
            self.assertFalse(comparison(case(100), invalid)["passed"])
        a, r, j = CONFIGS
        runs = {"twice": {a: case(100), r: case(99), j: case(98.9)}}
        self.assertEqual(decide(runs, CONFIGS)["candidate"], r)
        runs["twice"][j] = case(97)
        self.assertEqual(decide(runs, CONFIGS)["candidate"], j)
        pairs = {name: {a: case(100), j: case(98)} for name in HELD}
        self.assertEqual(decide(pairs, [a, j], prior_passed=False)["selected"], a)
        self.assertEqual(decide(pairs, [a, j], prior_passed=True)["selected"], j)
        pairs[next(iter(HELD))][j] = case(102)
        self.assertEqual(decide(pairs, [a, j], prior_passed=True)["selected"], a)


if __name__ == "__main__":
    unittest.main()

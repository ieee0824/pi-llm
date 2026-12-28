"""Test accounting on historical prompts and artificial small examples."""
from math import log
import unittest

import balance
import policies as p
from decisions import Choice, SKIP


class Work(unittest.TestCase):
    def test_separate_capture_speed_and_acceptance(self):
        old = dict(continued=190, output_continued=180, passes=100, hits=90, decode_s=4.)
        new = dict(continued=190, output_continued=175, passes=110, hits=80, decode_s=4.1)
        row = balance.decompose(1, old, new)
        self.assertAlmostEqual(row["count_log_loss"], log(1.1))
        self.assertLess(row["time_log_loss"], 0)
        self.assertAlmostEqual(row["total_log_loss"], log((180/4)/(175/4.1)))
        with self.assertRaises(AssertionError):
            balance.rates(dict(old, passes=99))

    def test_omit_held_out_before_selecting(self):
        runs = {"first":{1:1, 2:3, 3:4}, p.K:{1:2, 2:2, 3:4}, "last":{1:7, 2:1, 3:3}}
        self.assertEqual(p.choose(runs), p.K)
        self.assertEqual(p.choose(runs, 1), "last")
        runs["last"][1] = 10000
        self.assertEqual(p.choose(runs, 1), "last")
        self.assertLess(next(p.removed(runs))["reduction_pct"], 0)

    def test_copy_before_classification_and_cap(self):
        def run(tokens, cap):
            seq = [Choice(i, SKIP, 99, 90, SKIP, 0) for i in tokens]
            return p.copy_work([1,2,3,4,5,6,1,2], seq, 3, 80, cap)
        self.assertEqual(run([3,4,5,6,7], 5)[0], (0,0,0,1,1,1,1,0))
        self.assertEqual(run([3,4,5], 3)[0], (0,1,0,0,1,0,0,0))
        self.assertEqual(run([3,4,13,151645], 7)[1][0], (0,2,4,0))

    def test_match_previous_copy_first_implementation(self):
        seqs = p.c.p.load()
        qs, limit, _ = p.c.m.question_set("policy")
        for q, _, ids in qs:
            for depth in (1, 2, 3):
                _, trace = p.copy_work(ids, seqs[q], depth, 80, limit)
                self.assertEqual([t[:3] for t in trace],
                                 list(p.c.arrivals.bursts(ids, seqs[q], depth, limit)))

    def test_key_visits_include_repeated_positions_but_not_reused_prefill(self):
        row = dict(inputs=5, reuse=3, proposed=2, hits=1, w1=0, w2=0, w3=1, w4=0,
                   key_visits=72*(4+5+6+7+8))
        counts = (0,0,1,0,1,0,0,1)
        p.verify(row, counts, 21)
        with self.assertRaises(AssertionError):
            p.verify(row, counts, 13)


if __name__ == "__main__":
    unittest.main()

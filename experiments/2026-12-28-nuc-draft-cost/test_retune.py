import unittest
import retune as r


class Costs(unittest.TestCase):
    def test_discarded_positions(self):
        # One four-position verification rejected at the first proposal.
        self.assertEqual(r.keys(2, 3, 4), 6 + 7 + 8 + 9)
        record = (0, 0, 0, 1, 0, 0, 0, 2)
        reference = ([10., 12., 14., 16.], [2., 5., 9., 14.], .25)
        cost = r.weigh(record, 30, reference, (1., .125))
        self.assertEqual(cost.elapsed(0., .5), 16. + (30 - 14) * .25 + 1.)
        self.assertEqual(cost.elapsed(1., .5), 21. - 4. - 30 * .125)
        with self.assertRaises(AssertionError):
            r.keys(2, 3, 0)

    def test_holdout_and_stable_tie(self):
        def row(a, b, c):
            return {q: r.Cost(x, 0., 0) for q, x in enumerate((a, b, c), 1)}
        scores = {r.K: row(5, 5, 5), "a": row(8, 1, 3), "b": row(1, 7, 3)}
        omitted = list(r.leave_one(scores))
        self.assertEqual([x["draft"] for x in omitted[:3]], ["a", "b", "b"])
        self.assertEqual(omitted[-1]["selected_ms"], 18.)
        self.assertEqual(omitted[-1]["reduction_pct"], -20.)
        ties = list(r.leave_one({r.K: row(5, 5, 5), "a": row(5, 5, 5)}))
        self.assertEqual([x["draft"] for x in ties[:3]], [r.K] * 3)

    def test_negative_cost(self):
        with self.assertRaises(AssertionError):
            r.Cost(1, 2, 0).elapsed(1., 0.)


if __name__ == "__main__":
    unittest.main()

import sys
from pathlib import Path
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import analyze as a


class Split(unittest.TestCase):
    def test_phase_accounting(self):
        row = dict(phase=[60, 20, 3, 160, 60, 7], ticks=[0,60,9,6,22,7,12],
                   decode=[0,40,5,3,12,5,9,50,40,0,0,0,0], emit=[3,0,6,0],
                   total=160, hz=1000, predictions=3, gaps_ms=[51,53],
                   first_s=.070, skip_span_s=.007, decode_s=.104, total_s=.18, wall_s=.19)
        d = a.breakdown(row)
        self.assertEqual(d["first_ms"]["other_outside_model"], 3)
        self.assertEqual(d["post_ms"]["model"], 50)
        self.assertEqual(d["post_ms"]["unclassified"], 13)
        self.assertEqual(d["post_ms"]["within_q8_prepare"], 2)
        self.assertEqual(d["post_ms"]["outside_model"], 2)
        self.assertEqual(d["emit_per_prediction_ms"], 2)
        row["decode"][1] += 1
        with self.assertRaises(ValueError):
            a.breakdown(row)

    def test_increment(self):
        # Average times for a prefix of 100 at 105 ms and 99 new steps at 125 ms.
        a1, b1 = dict(ms=105), dict(ms=(10500+99*125)/199)
        self.assertAlmostEqual(a.combine([b1,a1], [199/99,-100/99])["ms"],125)

    def test_weights(self):
        sizes = a.q8_bytes()
        self.assertEqual(sizes.pop("total"), 2235187200)
        self.assertEqual(sum(sizes.values()), 2235187200)
        self.assertEqual(sizes["vocabulary"],248320*2048//32*34)


if __name__ == "__main__":
    unittest.main()

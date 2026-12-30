import sys
from pathlib import Path
from unittest import TestCase, main

sys.path.insert(0, str(Path(__file__).resolve().parent))
import weight_cost as w


class MatrixCostTests(TestCase):
    def test_decode_includes_all_output_heads_and_no_embedding_lookup(self):
        sizes = w.catalogue()
        single = w.Groups(1, 0, 0, 0)
        a, b = (single.operands(mode, sizes) for mode in (w.A, w.B))
        self.assertEqual(a, b)
        self.assertEqual(w.totals(a),
                         {"Q8_0": 2_235_187_200, "BF16": 354_418_688, "Q4_K": 566_231_040})
        self.assertEqual(a["Q8_0", "head"], 540_344_320)
        self.assertEqual(a["BF16", "head"], 8_388_608)

    def test_tiles_before_terminal_position_and_unbatched_remainders(self):
        for n in range(1, 34):
            positions, batches = n-1, [1]
            for width in (4, 2, 1):
                while positions >= width:
                    positions -= width
                    batches.append(width)
            g = w.Groups(n, batches.count(4), batches.count(2), 0)
            a, b = g.passes(w.A), g.passes(w.B)
            self.assertEqual(a["linear"], sum(max(1, i//2) for i in batches))
            self.assertEqual((a["four"], a["hc"], a["two"]), (n, n, n))
            self.assertEqual(b["two"], a["linear"])
            for key in ("linear", "four", "hc"):
                self.assertEqual(b[key], len(batches))
            self.assertEqual(b["head"], 1)
            self.assertEqual(b["single"], n)
            self.assertEqual(b["expert"], 320*n)

    def test_full_context_preserves_four_injection_rows(self):
        sizes = w.catalogue()
        g = w.Groups(2016, 503, 1, 0)
        a = g.operands(w.A, sizes)
        b = g.operands(w.B, sizes)
        for kind in ("Q8_0", "BF16"):
            self.assertEqual(a[kind, "single"], b[kind, "single"])
            self.assertEqual(a[kind, "hc"]-b[kind, "hc"],
                             1510*40*2*w.weight_bytes(kind, 8192, 256))
        self.assertEqual(a["Q8_0", "head"], b["Q8_0", "head"])

    def test_experts_only_share_within_the_known_inputs(self):
        sizes = w.catalogue()
        q = ("Q4_K", "expert")
        x = w.Groups(5, 1, 0, 640)
        self.assertEqual(x.operands(w.B, sizes)[q], 960 * 3 * 512 * 2048 // 256 * 144)
        with self.assertRaises(ValueError):
            x.passes(w.A)
        for g in (w.Groups(1, 0, 0, 1), w.Groups(4, 1, 0, 0), w.Groups(5, 1, 0, 641)):
            with self.assertRaises(ValueError):
                g.passes(w.B)

    def test_three_part_row_remainders_and_conservative_bound(self):
        for rows in (512, 2048):
            tails = set()
            for whole in range(rows):
                for split in (0, 1):
                    tails.add(whole % 4 + split + (rows-whole-split) % 4)
            self.assertEqual(tails, {0, 4})
        run = {w.A: [w.Groups(5, 1, 0, 0), {"expert": 100_000}],
               w.B: [w.Groups(5, 1, 0, 1), {"expert": 60_000}]}
        self.assertAlmostEqual(w.reduction(run), 40.)
        self.assertAlmostEqual(w.with_page_tails(run), 29.632)

    def test_wrong_mixer_counts_fail_closed(self):
        r = dict(mode=w.B[0], method=w.B[1], input=range(23), skipped=16, width=4,
                 audit=False, fours=1, twos=1, expert=[80, 240, 104], mixer=[160, 480]*2)
        self.assertEqual(w.prompt(r), w.Groups(7, 1, 1, 104))
        with self.assertRaises(ValueError):
            w.prompt(dict(r, mixer=[160, 480, 160, 400]))

    def test_first_prediction_is_outside_the_conditional_estimate(self):
        row = dict(phase=[1000, 800, 300, 1250, 925, 305], tokens=[0, 1, 2], hz=1000)
        answer = w.tail(row)
        self.assertEqual(answer["gain"], 100*5/245)
        self.assertEqual(answer["part"], 4)
        self.assertEqual(answer["total"], 125)
        self.assertIsNone(w.tail(dict(row, phase=row["phase"][:3]*2, tokens=[0])))
        with self.assertRaises(ValueError):
            w.tail(dict(row, phase=[6, 5, 2, 9, 7, 5]))


if __name__ == "__main__":
    main()

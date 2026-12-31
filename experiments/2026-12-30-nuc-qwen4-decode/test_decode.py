"""Offline checks for the fixed comparison, metric and reference guard."""
import copy
import json
from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import decode
import verify_all
from channel import valid_question


class DecodeTest(unittest.TestCase):
    def test_input_boundary_and_unchanged_short_example(self):
        prompts = decode.prompts()
        ids, n = prompts[decode.LONG]
        short, m = prompts[decode.SHORT]
        self.assertEqual((len(short), m, len(ids), n), (40, 17, 2032, 17))
        self.assertEqual(ids[:16] + ids[-24:], short)
        self.assertEqual(ids[16:-24], (short[16:33] * 118)[:1992])
        self.assertEqual(decode.anchors()[decode.SHORT]["input"], short)
        valid_question(ids, n)
        self.assertEqual(len(ids)+n-1, 2048)  # archived EFI boundary
        valid_question(ids, n + 1)  # extended EFI

    def test_order_and_prefix_hits(self):
        check = decode.schedule("check")
        self.assertEqual([t.cache for t in check], ["off", "off", "cold", "hit", "hit"])
        self.assertTrue(all(t.detailed for t in check))
        runs = decode.schedule("time")
        short, long = decode.CASES
        self.assertEqual([t.case for t in runs], [short, long, long, short, long, short, short, long])
        self.assertEqual([t.iteration for t in runs], [1, 1, 2, 2, 3, 3, 4, 4])
        self.assertTrue(all(t.method == "pair4" and t.cache == "hit" and not t.detailed for t in runs))

    def test_timing_excludes_first_and_teardown_but_counts_last_interval(self):
        r = dict(received_s=[180, 180.125, 180.25], eog=True, total_s=183.0)
        self.assertEqual(decode.interval_ms(r), 125)
        self.assertIsNone(decode.interval_ms(dict(received_s=[180])))
        self.assertEqual(decode.classify([5, 5, 5, -1], 8), "supported")
        self.assertEqual(decode.classify([20, 20, 20, 20], 8), "supported")
        self.assertEqual(decode.classify([-1, -1, 19, 19], 8), "inconsistent")
        self.assertEqual(decode.classify([0] * 4, 8), "opposite_or_zero")
        for delta in (4, 21):
            self.assertEqual(decode.classify([delta] * 4, 9), "outside_range")
        for delta in (15, None):
            self.assertEqual(decode.classify([delta] * 4, 7), "insufficient")
        with self.assertRaises(ValueError):
            decode.classify([10] * 3, 8)

    def test_rounds_are_paired_before_taking_median(self):
        rows = []
        for trial in decode.schedule("time"):
            i = trial.iteration - 1
            steps = ([100, 120, 140, 160] if trial.case == decode.SHORT else [110, 160, 150, 155])
            start = 2 if trial.case == decode.SHORT else 187
            rows.append(dict(case=trial.case, iteration=i + 1, tokens=[None] * 9,
                             received_s=[start + j * steps[i] / 1000 for j in range(9)],
                             first_s=start, total_s=start + 3, tps=7.0, predictions_per_s=8,
                             visible=8, eog=True))
        summary = decode.summarize(rows)
        self.assertAlmostEqual(summary["median_difference_ms"], 10)
        self.assertEqual(summary["slower_pairs"], 3)
        self.assertEqual(summary["decision"], "supported")
        with self.assertRaises(ValueError):
            decode.summarize(rows[:-1])

    def test_same_prompt_is_counted_once_only_after_matching_eog(self):
        seen = {}
        row = decode.anchors()[decode.SHORT]
        ref = dict(row, logits=row["stats"]["logits"])
        verify_all.add_reference(seen, ref)
        verify_all.add_reference(seen, dict(ref, case="twice", limit=32))
        self.assertEqual(len(seen), 1)
        with self.assertRaisesRegex(ValueError, "repeated reference"):
            verify_all.add_reference(seen, dict(ref, logits="0" * 64))
        with self.assertRaisesRegex(ValueError, "truncated"):
            verify_all.add_reference(seen, dict(ref, eog=False))

    def test_reference_digest_beyond_first_prediction(self):
        row = decode.anchors()[decode.SHORT]
        ref = copy.deepcopy(row)
        ref.pop("audit")
        ref["logits"] = ref.pop("stats")["logits"]
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "result.json"
            path.write_text(json.dumps({decode.SHORT: ref, decode.LONG: {}}))
            decode.compare([row], path)
            ref["logits"] = "0" * 64
            path.write_text(json.dumps({decode.SHORT: ref, decode.LONG: {}}))
            with self.assertRaisesRegex(ValueError, "vocabulary digest"):
                decode.compare([row], path)


if __name__ == "__main__":
    unittest.main()

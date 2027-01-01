"""Check that counter discrepancies and corrupted evidence cannot pass."""
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import analyze_small as analyze


def trial():
    identity = dict(input_hash="prompt", limit=8, revision=analyze.REVISION,
                    predictions="tokens", eog=False, first="first", logits="scores", routes="trace")
    rows = []
    for mode, policy in [(0, "off"), (4, "pipeline")]:
        rows.append(dict(mode=mode, policy=policy, round=0, audit=True, inputs=64, skipped=0,
                         identity=identity.copy(), visible=8, predictions=8, tps=10.,
                         first_s=.3, wall_s=1.2, total_s=1., wall_tps=8/1.2,
                         spec=[1, 1, 4, 3] if mode else [0]*4, evaluated=8 if mode else 7,
                         entered=[10]*4, restored=[10]*4, memory=dict(free_bytes=100),
                         draft=dict(proposed=4, triples=1, wait_s=.01) if mode else {},
                         hz=1000, decode=[0, 30, 1], phase=[100, 10, 0, 800, 40, 0],
                         opt=[10, 20, 0, 0, 0, 0, 0, 0], private="redacted"))
    return dict(case="smoke", trial=1, cold=False, modes=["off", "pipeline"], limit=8,
                revision=analyze.REVISION, plan=analyze.PLAN, prefill=analyze.METHOD, qsa=7,
                spec=0, opt=analyze.OPT, rounds=0, rows=rows, input_hash="prompt", control=identity)


class Evidence(unittest.TestCase):
    def test_fields(self):
        out = analyze.report(trial())
        self.assertEqual(out["rows"][1]["evaluated"], 8)
        self.assertNotIn("redacted", str(out))

    def test_reject(self):
        for invalid in (dict(entered=[0]*4), dict(restored=[1]*4), dict(evaluated=7),
                        dict(draft=dict(proposed=3, triples=1)), dict(tps=float("inf")),
                        dict(decode=[1, 3]), dict(visible=7), dict(policy="pair"), dict(round=1)):
            d = trial()
            d["rows"][1].update(invalid)
            with self.subTest(invalid=invalid), self.assertRaises(ValueError):
                analyze.report(d)
        d = trial()
        d["rows"][1]["identity"]["routes"] = "changed"
        with self.assertRaises(ValueError):
            analyze.report(d)


if __name__ == "__main__":
    unittest.main()

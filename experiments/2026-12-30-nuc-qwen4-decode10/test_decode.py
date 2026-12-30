"""Check counter and selection failures using the already-published m profile."""
import copy
from pathlib import Path
import sys
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import decode_study as d


def profile(row):
    # Synthetic post-first counters for exercising the parser, never for reports.
    r = copy.deepcopy(row)
    ticks = [v//2 for v in r["stats"]["ticks"]]
    ticks[1] = r["phase"][4] - r["phase"][1]
    r["decode"] = [*ticks, 829*(len(r["tokens"])-1), r["calls"]//2,
                   *([1000 if r["audit"] else 0]*4)]
    return r


class DecodeTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.base = d.original("dedup")
        cls.sample = profile(cls.base)

    def test_old_control_for_all_modes(self):
        for m in d.MODES:
            r = dict(self.sample, mode=m)
            d.q8.check_answer(r)
            d.q8.match(r, self.base)
            d.combined.mixers.verify_counts(r, r["expert"], r["mixer"])
            cost = d.metrics(r)
            self.assertEqual(cost["tail_q8_ms"], cost["post_q8_ms"])
            self.assertAlmostEqual(cost["tail_model_ms"],
                                   sum(cost["post_"+key+"_ms"] for key in d.TICKS))
            self.assertEqual(cost["jobs_per_step"], 829)

    def test_no_development_leak(self):
        known = d.q8.previous()
        inputs = d.questions(known, "develop")
        self.assertEqual(inputs[d.DEV], (self.base["input"], 32))
        self.assertEqual(known[d.DEV]["tokens"], self.base["tokens"][:32])
        self.assertFalse(known[d.DEV]["audit"])
        for k in d.CASES:
            self.assertNotIn(k, inputs)
        self.assertEqual(len(set(p[1] for p in d.CASES.values())), 2)

    def test_untimed_only_for_audit_and_prime(self):
        for stage in d.STAGES:
            trials = list(d.schedule(stage, d.MODES[-1]))
            if stage == "edge":
                self.assertEqual(tuple(t.case for t in trials), d.EDGE)
                self.assertTrue(all(t.cache == "off" and t.turn == 0 for t in trials))
                continue
            prev = None
            counts = {}
            for t in trials:
                if t.case == "prime":
                    self.assertNotEqual(t.config, prev)
                    self.assertEqual((t.cache,t.turn), ("cold",0))
                    prev = t.config
                    continue
                self.assertEqual(t.config, prev)
                self.assertEqual(t.cache, "hit")
                counts.setdefault(t.config[0], []).append(t.turn)
            self.assertEqual(len(counts), 9 if stage == "develop" else 2)
            self.assertTrue(all(turns == list(range(5)) for turns in counts.values()))
        a,b = d.BASE, d.MODES[-1]
        self.assertEqual(d.orders((a,b)), ((a,b),(a,b),(b,a),(b,a),(a,b)))

    def test_incomplete_or_overlapping_counts(self):
        for i,v in ((0,1),(1,1),(2,0),(3,-1),(4,1<<60),(5,0.1),(6,False),
                    (7,1),(8,self.base["calls"]),(9,0),(12,0)):
            r = copy.deepcopy(self.sample)
            r["decode"][i] = v
            with self.subTest(i=i), self.assertRaises(ValueError):
                d.metrics(r)
        with self.assertRaises(ValueError):
            d.metrics(dict(self.sample, audit=False))
        with self.assertRaises(ValueError):
            d.metrics(dict(self.sample, decode=self.sample["decode"][:-1]))

    def test_missing_or_changed_digest(self):
        for key in ("routes","logits"):
            r = copy.deepcopy(self.sample)
            r["stats"][key] = "a"*64
            with self.assertRaises(ValueError):
                d.q8.match(r, self.base)
        with self.assertRaises(ValueError):
            d.q8.check_answer(dict(self.sample, tps=float("inf")))

    def test_selection_excludes_outliers_and_small_changes(self):
        a,b = d.BASE, d.MODES[-1]
        def result(rate, peak=1000):
            rows = []
            for turn, order in enumerate(d.orders((a,b))):
                for mode in order:
                    r = copy.deepcopy(self.sample)
                    r.update(mode=mode, audit=turn==0, iteration=turn)
                    if mode == b:
                        r["decode"][-1] = peak
                    if turn:
                        r["decode"][-4:] = [0]*4
                        r["tps"] = 9.0 if mode == a else rate[turn-1]
                    rows.append(r)
            return d.summarize(rows, {}, "dedup", (a,b))["results"]
        self.assertEqual(d.choose(result([9.04]*4)), a)
        self.assertEqual(d.choose(result([8,8,11,11])), a)
        self.assertEqual(d.choose(result([11]*4, 10**7)), a)
        passing = result([8,10,10,11])
        self.assertTrue(passing[b]["reached"])
        self.assertEqual(d.choose(passing), b)
        self.assertEqual(d.choose({**passing, "z-tvfast":passing[b]}), "z-tvfast")

    def test_interval_accounting_retains_the_stop_cost(self):
        import decode_report
        # 9 intervals in groups of 2, 2, 2 and 3. The last response is EOG.
        row = dict(received_s=list(range(4,14)), tokens=[1]*10, visible=9,
                   eog=True, decode_s=9)
        self.assertEqual(decode_report.quarters(row), [1,1,1,2/3])
        for update in (dict(visible=10), dict(eog=False), dict(decode_s=10),
                       dict(received_s=[0]*10), dict(tokens=[])):
            with self.assertRaises(ValueError):
                decode_report.quarters({**row, **update})
        self.assertEqual(decode_report.quarters(dict(row, eog=False, visible=10)), [1]*4)

    def test_latency_budget_includes_stop_and_does_not_clip_clock_difference(self):
        import decode_report
        row = dict(tokens=[1]*11, visible=10, eog=True, decode_s=0.95)
        with patch.object(d, "metrics", return_value={"tail_model_ms":96}):
            self.assertEqual(decode_report.latency_budget(row), (95, -1, 90, 5))
            self.assertEqual(decode_report.latency_budget(dict(row, visible=11, eog=False)),
                             (95, -1, 100, -5))
            for tail in (dict(tokens=[]), dict(visible=11), dict(eog=False)):
                with self.assertRaises(ValueError):
                    decode_report.latency_budget({**row, **tail})

    def test_replay_has_no_network_path(self):
        with patch.object(d.q8, "client") as client:
            with self.assertRaises(FileNotFoundError):
                d.run(d.HERE/"no-such-directory", "develop")
            client.assert_not_called()


if __name__ == "__main__":
    unittest.main()

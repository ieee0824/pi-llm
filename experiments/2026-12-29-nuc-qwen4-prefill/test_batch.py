"""CPU-free checks of group schedules, selection and confirmation policy."""
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0,str(Path(__file__).resolve().parent))
import batch


class BatchTest(unittest.TestCase):
    def test_group_counts_valid_at_all_lengths(self):
        for method in batch.METHODS:
            for start in (0,16):
                for n in range(start+1,2049):
                    a,b=batch.sizes(method,n,start)
                    self.assertLess(2*a+4*b+start,n)
                    if method=="off":
                        self.assertEqual((a,b),(0,0))
                    else:
                        self.assertLess(n-1-start-2*a-4*b,2)
                        if method.endswith("2"):
                            self.assertEqual(b,0)
                        else:
                            self.assertLess(a,2)
        for args in (("bad",16,0),("off",16,16),("pair4",16,2)):
            with self.assertRaises(ValueError):
                batch.sizes(*args)

    def test_method_order_and_edge_inputs(self):
        dev=list(batch.schedule("develop",None))
        self.assertEqual(len(dev),35)
        self.assertEqual(tuple(t.method for t in dev[:7]),batch.METHODS)
        edge=list(batch.schedule("edge","reuse4"))
        self.assertEqual(len(edge),14)
        self.assertTrue(all(t.detailed for t in edge))
        inputs=batch.prompts("edge",batch.prior())
        self.assertEqual(len(inputs["long"][0]),256)
        for n in batch.EDGE:
            self.assertEqual(len(inputs[f"edge{n}"][0]),n)
        self.assertEqual(inputs["edge17"][0][:16],batch.HEADER)
        self.assertIn(248046,inputs["edge31"][0][16:])
        for stage,mode in (("develop","pair2"),("edge",None),("confirm","off")):
            with self.assertRaises(ValueError):
                list(batch.schedule(stage,mode))

    def test_one_warmup_per_distinct_cache_key_and_exact_coverage(self):
        for m in batch.METHODS[1:]:
            active=None
            seen=set()
            trials=list(batch.schedule("confirm",m))
            for t in trials:
                if t.cache=="cold":
                    self.assertTrue(t.detailed)
                    self.assertEqual(t.case,"prime")
                    active=t.method
                elif t.cache=="hit":
                    self.assertEqual(t.method,active)
                else:
                    active=None
                if t.detailed:
                    seen.add(t.key)
                self.assertIn(t.key,seen)
            for case in batch.HELD:
                for method in ("off",m):
                    for cache in ("off","hit"):
                        self.assertEqual([t.iteration for t in trials if t.key==(case,method,cache)],
                                         list(range(5)))

    def test_winner_requires_three_wins_and_prefers_simple_methods_within_one_percent(self):
        pairs={f"off/{k}":dict(first_s=dict(improvement_pct=1.,wins=4))
               for k in batch.METHODS[1:]}
        data=dict(timing={k:dict(first_s=dict(median=7.)) for k in batch.METHODS},pairs=pairs)
        data["timing"]["pair4"]["first_s"]["median"]=6.5
        s=batch.select(data)
        self.assertEqual(s["choice"],"pair4")
        self.assertFalse(s["supported"])
        pairs["off/pair4"]["first_s"]=dict(improvement_pct=7.,wins=4)
        pairs["off/order4"]["first_s"]=dict(improvement_pct=6.,wins=2)
        data["timing"]["order4"]["first_s"]["median"]=6.55
        self.assertEqual(batch.select(data)["choice"],"pair4")
        pairs["off/order4"]["first_s"]["wins"]=3
        s=batch.select(data)
        self.assertEqual(s["choice"],"order4")
        self.assertTrue(s["supported"])

    def test_declines_cached_regression_or_five_percent_decode_loss(self):
        def scenario(hit,speed):
            results={}
            for k in batch.HELD:
                for cache in ("off","hit"):
                    evidence=dict(first_s=dict(improvement_pct=7 if cache=="off" else hit,wins=4))
                    if speed is not None:
                        evidence["tps"]=dict(improvement_pct=speed)
                    results[k+"/"+cache]=dict(pairs={"off/pair4":evidence})
            return batch.confirm(results,"pair4")
        for s in scenario(0,None).values():
            self.assertTrue(all(s.values()))
        for s in scenario(-0.1,-5.0).values():
            self.assertEqual(s,dict(unshared=True,cached=False,continued=False))

    def test_reuses_previous_development_and_long_inputs(self):
        old=batch.prior()
        self.assertEqual(old["twice"]["input"][:16], batch.HEADER)
        self.assertEqual(old["long"]["input"],batch.prompts("edge",old)["long"][0])

    def test_rejects_prior_or_duplicate_confirmation_inputs_on_replay(self):
        old = batch.prior()
        saved = [
            {"case": case, "input": batch.HEADER + [i, 1, 2, 3]}
            for i, case in enumerate(batch.HELD)
        ]
        held = batch.HEADER + [987, 123, 456]
        # No final measurements or tokenizer needed to test this path.
        with tempfile.TemporaryDirectory() as tmp, patch.object(batch, "HERE", Path(tmp) / "test"):
            for folder, phase in (("smp", "confirm"), ("compute", "seed-confirm"),
                                  ("prefix", "prefix-confirm")):
                path = Path(tmp) / ("2026-12-29-nuc-qwen4-" + folder) / "results" / phase
                path.mkdir(parents=True)
                (path / "runs.jsonl").write_text(json.dumps({"input": held}) + "\n")
            good = batch.prompts("confirm", old, saved)
            for record in saved:
                self.assertEqual(good[record["case"]][0], record["input"])
            for conflict in (held, old["twice"]["input"], saved[0]["input"]):
                bad = [saved[0], dict(saved[1], input=conflict)]
                with self.assertRaisesRegex(ValueError, "duplicate evaluation"):
                    batch.prompts("confirm", old, bad)


if __name__=="__main__":
    unittest.main()

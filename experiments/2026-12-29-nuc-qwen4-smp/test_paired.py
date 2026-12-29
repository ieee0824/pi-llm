"""Offline controls for cache hits and counterbalanced follow-up trials."""
import json
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock, call, patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import selection
from paired import clear_template, HEADER, SNAP, FINAL, orders, originals, plan, prefix, prompt_set, summarize


class Test(unittest.TestCase):
    def test_counterbalance(self):
        pair = ("pfast", "sfast")
        self.assertEqual(orders(pair), (pair, pair[::-1], pair[::-1], pair))
        self.assertEqual(len(list(plan("tie", pair))), 18)
        self.assertEqual(len(list(plan("seed", pair))), 10)
        confirm = list(plan("seed-confirm", pair))
        self.assertEqual(len(confirm), 20)
        self.assertEqual([r.plan for r in confirm if r.audit], list(pair+pair[::-1]))
        for key in FINAL["seed-confirm"]:
            for mode in pair:
                self.assertEqual([r.iteration for r in confirm if r.plan == mode and r.case == key],
                                 list(range(5)))
        for args in (("tie", ["fast"]), ("prefix", pair), ("seed-confirm", ("pfast", "fast")),
                     ("seed-confirm", ("pfast", "s8fast"))):
            with self.assertRaises(ValueError):
                list(plan(*args))

    def test_rank_uses_development_only_and_latest_occurrence(self):
        def samples(path, stage):
            self.assertIn(stage, ("speed", "panels", "gates"))
            rows = [dict(iteration=1, width=4, mode="experts", audit=False,
                         total_s=1 if stage=="speed" else 11)]
            if stage == "gates":
                rows.extend((dict(iteration=1, width=4, mode="fast", audit=False, total_s=10),
                             dict(iteration=1, width=4, mode="pfast", audit=False, total_s=10.14)))
            return rows, {}
        with patch.object(selection, "read_stage", side_effect=samples):
            result=selection.choose(Path("."))
        self.assertEqual(result["candidates"], ["fast","pfast"])
        self.assertIsNone(result["winner"])

    def test_tie_uses_per_pair_margin_and_cost(self):
        group=["pfast","p8fast"]
        for extra, winner in ((0.004,"p8fast"), (0.010,"pfast")):
            data=[dict(iteration=i,mode=mode,total_s=1+cost,stats=dict(jobs=42))
                  for i in range(1,9) for mode,cost in zip(group, (0,extra))]
            with patch.object(selection,"candidates",return_value=([],group,{})), \
                    patch.object(selection,"collect",return_value=(data,{})), \
                    patch.object(selection,"match"), patch.object(selection,"Replay"):
                report=selection.choose(Path("."), Path("tie"))
            self.assertEqual(report["winner"], winner)

    def test_header(self):
        data = prompt_set("prefix", originals())
        self.assertEqual(data["short"], (HEADER, 1))
        self.assertEqual(data["near"][0][:15], HEADER[:15])
        self.assertNotEqual(data["near"][0][15], HEADER[-1])
        trials = list(plan("prefix", ["pfast"]))
        self.assertEqual(len(trials), 19)
        self.assertEqual((trials[1].arm, trials[1].audit, trials[2].hit), ("cold", False, True))
        self.assertTrue(trials[-1].hit)
        self.assertTrue(all(not r.hit for r in trials if r.case != "twice"))
        cases = list(plan("prefix-confirm", ["pfast"]))
        self.assertEqual(len(cases), 20)
        self.assertEqual([r.hit for r in cases if r.audit], [False, True, True, False])
        self.assertFalse(set(FINAL["seed-confirm"]) & set(FINAL["prefix-confirm"]))

    def test_ordinary_benchmarks_exclude_prefix_reuse(self):
        for reply in ("Q4 PREFIX 0 0 0 0", "ERROR Q4 command"):
            q = Mock()
            q.ask.return_value = reply
            clear_template(q)
            q.ask.assert_called_once_with("Q4 PREFIX CLEAR")
        for reply in ("Q4 PREFIX 1 1 0 66813952", "Q4 PREFIX 0 0 16 0", "ERROR Q4 halted"):
            q = Mock()
            q.ask.return_value = reply
            with self.assertRaises(ValueError):
                clear_template(q)

    def test_held_out_disjoint_from_development_and_previous_confirmation(self):
        earlier = next(json.loads(row)["input"] for row in
                       (Path(__file__).resolve().parent / "results/confirm/runs.jsonl")
                       .read_text().splitlines())
        rows = [dict(case=key, input=HEADER+[i, 134]) for i, key in enumerate(FINAL["seed-confirm"])]
        self.assertEqual(prompt_set("seed-confirm", originals(), rows)["week"][0], rows[0]["input"])
        for duplicate in (earlier, rows[0]["input"]):
            with self.assertRaisesRegex(ValueError, "repeated prompt"):
                prompt_set("seed-confirm", originals(), [rows[0], dict(rows[1], input=duplicate)])

    def test_control_frame(self):
        q = Mock()
        prefix(q, "CLEAR", False, False, False)
        prefix(q, "ON", True, True, False)
        prefix(q, "", True, True, True)
        self.assertEqual(q.ask.call_args_list, [
            call("Q4 PREFIX CLEAR", "Q4 PREFIX 0 0 0 0"),
            call("Q4 PREFIX ON", f"Q4 PREFIX 1 1 0 {SNAP}"),
            call("Q4 PREFIX", f"Q4 PREFIX 1 1 16 {SNAP}")])

    def test_no_cached_profile_with_wrong_denominator(self):
        rows = [dict(case="a", iteration=i, arm=arm, skipped=skip, first_s=value, total_s=value+1, received_s=[value],
                     tps=None, full_tps=1.0, predictions_per_s=None, hz=1, input=[1]*20,
                     tokens=[42], stats=dict(jobs=4, total=5, ticks=[0]*7))
                for i in range(1,5) for arm,skip,value in (("off",0,3), ("hit",16,2))]
        result = summarize(rows)["a"]
        self.assertNotIn("q8_ms", result["timing"]["hit"])
        self.assertEqual(result["comparisons"]["off/hit"]["first_s"]["wins"],4)
        self.assertIsNone(result["timing"]["hit"]["tps"])


if __name__ == "__main__":
    unittest.main()

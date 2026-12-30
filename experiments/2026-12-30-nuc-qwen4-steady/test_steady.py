"""Check the independent arithmetic and delivery controls without a board."""
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock, call

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-29-nuc-qwen-moe"))
import terminal as t
sys.path.insert(0, str(HERE))
import steady_study as u
import emit_trials as e
import stride_model as stride


class DeliveryTests(unittest.TestCase):
    def test_tile_experiment_only_changes_the_q8_method(self):
        pair = ("nt-ar-fc-du16-tvfast", "nt-ar-bc-du16-tvfast")
        for base in e.modes(*pair):
            names = stride.options(base)
            self.assertEqual(len(set(names)), 5)
            self.assertEqual(names[0], base)
            for alt in names[1:]:
                self.assertEqual(alt.startswith("tx-"),base.startswith("tx-"))
                self.assertEqual(t.layouts(base),t.layouts(alt))
                self.assertEqual(t.line_size(alt),0)
            tests = [row for row in e.schedule(names) if row.case=="dedup"]
            self.assertEqual(len(tests),25)
            for turn in range(5):
                self.assertCountEqual((row.config[0] for row in tests if row.turn==turn),names)
            self.assertEqual(stride.comparison(base,base),u.d.BASE)
            self.assertEqual(stride.comparison(names[2],base),base)
        with self.assertRaises(ValueError):
            stride.options("nt-car-fc-du16-tvfast")

    def test_ack_counts_include_the_last_synchronous_line(self):
        name = "fc-du16-tvfast"
        r = dict(mode="tx-"+name, tokens=[7,8,9])
        for good in ([3,2,100,35], [3,0,123,0]):
            e.validate(r, good)
        for bad in ([4,0,100,0], [3,3,100,35], [3,0,10,1], [3,1,10,11],
                    [3,0,0,0], [3,1,12,0], [3,-1,12,0]):
            with self.assertRaises(ValueError):
                e.validate(r, bad)
        with self.assertRaises(ValueError):
            e.validate(dict(r, mode=name), [3,1,100,30])

    def test_delivery_counterbalance_and_individual_component(self):
        a,b,c,f = e.modes("fc-du16-tvfast","bc-du16-tvfast")
        trials = list(e.schedule((a,b,c,f)))
        self.assertEqual([r.config[0] for r in trials if r.turn],
                         [a,b,c,f,f,c,b,a,c,f,a,b,b,a,f,c])
        groups,results={},{}
        for name,gain,send,early in [(a,0,2000,0),(b,0.02,2000,0),
                                      (c,0.06,1000,1),(f,0.061,1000,1)]:
            rows = [dict(iteration=n,tps=9+gain,hz=1_000_000,
                         emit=[2,early,send,50*early]) for n in range(1,5)]
            groups[name]=rows
            results[name]=dict(values=dict(tps=dict(median=9+gain),**e.delivery(rows)),
                               improved=gain>0.05)
        self.assertEqual(e.select((a,b,c,f),results),c)
        summary=e.compare(a,c,groups,results,"send_ms")
        self.assertTrue(summary["supported"])
        self.assertEqual(summary["ms_saved"],0.5)
        self.assertFalse(e.compare(a,b,groups,results,"send_ms")["supported"])
        self.assertTrue(e.compare(f,b,groups,results,"send_ms")["contrary"])

    def test_pair_chosen_from_two_confirmations_before_retesting_bf16(self):
        proposed = "nt-ar-fc-du16-tvfast"
        alternative = "nt-ar-bc-du16-tvfast"
        prior = {key: dict(chosen=proposed, results={proposed: dict(improved=True)})
                 for key in u.l.CASES}
        self.assertEqual(u.pair(prior), (proposed, alternative))
        prior["moving"]["results"][proposed]["improved"] = False
        self.assertEqual(u.pair(prior), (u.ORIGINAL, "bc-du16-tvfast"))
        with self.assertRaises(ValueError):
            u.pair({"tour":prior["tour"]})
        self.assertEqual(u.selection(proposed, alternative, dict(base=proposed,chosen=proposed)),
                         (u.s.BASE,proposed))
        self.assertEqual(u.selection(proposed, alternative, dict(base=proposed,chosen=alternative)),
                         (proposed,alternative))

    def test_paired_trials_are_full_length_not_short_repetitions(self):
        modes = ("fc-du16-tvfast", "bc-du16-tvfast")
        trials = list(u.s.schedule("dedup", modes[1], base=modes[0]))
        main = [row for row in trials if row.case != "prime"]
        self.assertEqual([row.config[0] for row in main],
                         [modes[i] for i in (0,1,0,1,1,0,1,0,0,1)])
        self.assertTrue(all(row.case=="dedup" and row.cache=="hit" for row in main))
        self.assertEqual(u.s.control("dedup")["limit"], 128)

    def test_delivery_names_are_a_strict_subset_and_keep_the_same_panels(self):
        self.assertEqual(len(t.EMIT_PLANS), 2*(8+4*4))
        for mode, base in t.EMIT_PLANS.items():
            self.assertEqual(t.layouts(mode), t.layouts(base))
            self.assertEqual(t.line_size(mode), t.line_size(base))
            self.assertEqual(t.layouts(base), (t.ROUTER_BYTES,t.EXPERT_BYTES,t.DENSE_BYTES))
            self.assertEqual(mode, "tx-" + base)
        for bad in ("tx-x", "tx-du16", "tx-tx-bc-du16", "tx-fc-u16", "tx-q4-co-bc-du16"):
            self.assertNotIn(bad+"-tvfast", t.ALL_PLANS)

    def test_negotiate_before_touching_mode_or_memory(self):
        for name, base in t.EMIT_PLANS.items():
            tags = ["Q8", "JOINT", "BLOCK4", "EXPERT", "MIXER", "DECODE", "STREAM", "DENSE"]
            if t.STRIDE_PLANS.get(base, base) in t.LINE_PLANS:
                tags.append("LINE")
            if base in t.STRIDE_PLANS:
                tags.append("STRIDE")
            caps = ["Q4 " + cap + " 1" for cap in tags]
            q = Mock()
            q.ask.side_effect = [*caps, "ERROR Q4 command"]
            with self.assertRaises(ValueError):
                t.q8_selection(q, name)
            self.assertEqual(q.ask.call_args_list[-1], call("Q4 EMIT"))
            self.assertNotIn(call("Q4 PACK"), q.ask.call_args_list)
            q.ask.side_effect = [*caps, "Q4 EMIT 1"]
            self.assertEqual(t.q8_selection(q, name), (name,"mix4"))
            q.ask.side_effect = caps
            self.assertEqual(t.q8_selection(q, base), (base,"mix4"))


if __name__ == "__main__":
    unittest.main()

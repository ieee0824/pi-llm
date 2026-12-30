"""Independent checks of HC trial order, job counts, guard accounting and decisions."""
from collections import Counter
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import mixers as m
import check_options
from q8study import sizes

ALL = tuple((m.experts.PV, method) for method in m.METHODS)
P, Q, F, M = ALL


def samples(first=10., q8=3., bf=1., tps=8.):
    return [dict(first_s=first, combined_ms=q8+bf, bf16_ms=bf, tps=tps, all_q8_ms=q8,
                 predictions_per_s=tps, tail_q8_ms=1., all_model_ms=8., total_s=first+2,
                 all_prep_ms=.1) for _ in range(4)]


class Experiment(unittest.TestCase):
    def test_development_uses_balanced_orders_and_one_fixed_mode(self):
        rows = list(m.schedule("develop", ALL))
        self.assertEqual([r.config for r in rows if r.spec[3]], list(ALL))
        orders = ((P, Q, M, F), (Q, F, P, M), (F, M, Q, P), (M, P, F, Q))
        for i, expected in enumerate(orders):
            self.assertEqual(tuple(r.config for r in rows if r.turn == i+1), expected)
            self.assertEqual(Counter(r.config for r in rows[4+i::4]), Counter(ALL))
        for bad in ((*ALL[:-1], (m.experts.A, "mix4")), ALL[:3], ALL[::-1]):
            with self.assertRaises(ValueError):
                list(m.schedule("develop", bad))

    def test_confirmation_and_boundary_probes(self):
        rows = list(m.schedule("confirm", ALL, Q))
        ready = None
        self.assertEqual(len(rows), 36)
        for t in rows:
            if t.case == "prime":
                self.assertEqual((t.turn, t.cache), (0, "cold"))
                ready = t.config
            else:
                self.assertEqual((ready, t.cache), (t.config, "hit"))
        for i, key in enumerate(m.HELD):
            items = [r for r in rows if r.case == key]
            self.assertEqual([r.spec[3] for r in items], [True]*2 + [False]*8)
            expected = [P, Q, Q, P] if i == 0 else [Q, P, P, Q]
            self.assertEqual([r.config for r in items[2::2]], expected)
            self.assertEqual(Counter(r.config for r in items), {P: 5, Q: 5})
        edge = list(m.schedule("edge", ALL, F))
        self.assertEqual([t.case for t in edge], [*m.experts.blocks.EDGES, "long2032"])
        self.assertTrue(all(t.spec[3] and t.config == F for t in edge))
        with self.assertRaises(ValueError):
            list(m.schedule("confirm", ALL, P))

    def test_selection_uses_combined_time_and_independent_checks(self):
        base = samples()
        good = samples(9.8, 3.05, .85)
        slower_combined = samples(9.5, 2.5, 1.6)
        slow_tail = samples(9.4, 2.5, 1., 7.9)
        dev = m.select({P:base, Q:slower_combined, F:good, M:slow_tail}, ALL)
        self.assertTrue(dev["qualified"])
        self.assertEqual(dev["candidate"], F)
        self.assertEqual(len(dev["effects"]), 2)
        held = {k:{P:base, F:good} for k in m.HELD}
        self.assertEqual(m.decision(held, P, dev)["selected"], F)
        held["books"][F] = good[:2]+base[2:]
        self.assertEqual(m.decision(held, P, dev)["selected"], P)
        self.assertTrue(m.assess(good, base)["slower"])
        tie = m.select({P:base, Q:good, F:good, M:good}, ALL)
        self.assertEqual(tie["candidate"], Q)
        nope = m.select(dict.fromkeys(ALL, base), ALL)
        self.assertFalse(nope["qualified"])
        self.assertEqual(m.decision({k:{P:base, Q:good} for k in m.HELD}, P, nope)["selected"], P)

    def test_expert_and_mixer_jobs_are_independent(self):
        n, f = sizes("pair4", 40, 0)
        row = dict(mode=m.experts.A, method="both4", case="twice", input=range(40),
                   tokens=range(17), skipped=0, twos=n, fours=f)
        old = m.experts.blocks.expected_jobs(row)
        for mode in m.experts.MODES:
            grouped = mode not in (m.experts.A, m.experts.V)
            expert = [400, 1520, 3304] if grouped else [0]*3
            for method, hc in zip(m.METHODS, ([0]*4, [800, 3040, 0, 0],
                                              [0, 0, 800, 3040], [800, 3040]*2), strict=True):
                jobs = old - 1120*grouped - 2240*hc.count(800)
                r = dict(row, mode=mode, method=method, stats=dict(jobs=jobs))
                m.verify_counts(r, expert, hc)
                for bad in ([hc[0]+1]+hc[1:], hc[:3], [False]+hc[1:], [0, 0, 1, 3]):
                    with self.assertRaises(ValueError):
                        m.verify_counts(r, expert, bad)
                with self.assertRaises(ValueError):
                    m.verify_counts(dict(r, stats=dict(jobs=jobs-1)), expert, hc)

    def test_observe_replays_the_counters_for_one_position(self):
        row = dict(mode="tvfast", method="mix4", case="sample", input=[4], tokens=[9],
                   skipped=0, twos=0, fours=0, stats=dict(jobs=829))
        q = Mock()
        good = ["Q4 JOINT LAST 303 0 0", "Q4 EXPERT LAST 0 0 0", "Q4 MIXER LAST 0 0 0 0"]
        q.ask.side_effect = good*3
        m.observe(q, row, False)
        m.observe(q, row, True)
        row["mixer"][-1] = 1
        with self.assertRaises(ValueError):
            m.observe(q, row, True)
        for bad in ("Q4 MIXER LAST 0 0 0", "Q4 MIXER LAST 0 -1 0 0", "Q4 MIXER LAST 0 0 0 0 0"):
            q.ask.side_effect = [*good[:-1], bad]
            with self.assertRaises(ValueError):
                m.observe(q, row, False)

    def test_all_terminal_combinations_agree_on_dispatch_and_status(self):
        trials = check_options.trials()
        self.assertEqual(len(trials), 69)
        self.assertEqual(len({t.config for t in trials}), 69)
        for trial in trials:
            mode, method = trial.config
            joint = mode.startswith(("j-", "r-"))
            grouped = mode in m.experts.MODES[2:]
            jobs = 10160 - 400*grouped - 172*mode.startswith("j-")
            jobs -= 1600 if method == "mix4" else 800
            row = dict(case=trial.case, input=range(15), tokens=[31, 32], skipped=0, audit=True,
                       method=method, mode=mode, twos=1, fours=3, stats=dict(jobs=jobs))
            joint_line = "Q4 JOINT LAST " + ("4698 116 136" if joint else "4834 0 0")
            expert_line = "Q4 EXPERT LAST " + ("160 560 923" if grouped else "0 0 0")
            a, b = "320 1120", "0 0"
            hc_line = "Q4 MIXER LAST " + {"mixq4":a+" "+b, "mixb4":b+" "+a,
                                          "mix4":a+" "+a}[method]
            q = Mock()
            status = [joint_line] if joint else [expert_line] if grouped else []
            q.ask.side_effect = [joint_line, expert_line, hc_line, *status, hc_line]*2
            check_options.observe(q, row, False)
            check_options.observe(q, row, True)
            self.assertEqual(q.ask.call_count, 2*(4+int(joint or grouped)))

    def test_arithmetic_probe_accounting(self):
        self.assertEqual(m.empty_mixer.accounting(True), (192, 0, [8, 0, 0, 0], [28, 0, 0, 0]))
        self.assertEqual(m.empty_mixer.accounting(False),
                         (101424, 20, [1068]*4, [312, 300, 300, 300]))


if __name__ == "__main__":
    unittest.main()

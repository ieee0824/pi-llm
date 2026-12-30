"""Check schedule, units, terminal negotiation and anti-replay of invalid sizes."""
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock, call

sys.path.insert(0, str(Path(__file__).resolve().parent))
import line_study as l
import micro_line as m
from line_study import s, terminal as t


class TestLine(unittest.TestCase):
    def test_macro_pairs(self):
        for base in s.MODES[1:]:
            modes = l.options(base)
            self.assertEqual(len(set(modes)), 8)
            samples = list(s.schedule("develop", None, modes=modes, base=base))
            self.assertEqual(len(samples), 78)
            self.assertEqual(sum(r.turn > 0 for r in samples), 32)
            self.assertEqual([r.config[0] for r in samples if r.turn == 1], list(modes))
            pairs = list(s.schedule("dedup", modes[-1], modes=modes, base=base))
            self.assertEqual([p.config[0] for p in pairs if p.turn],
                             [base, modes[-1], modes[-1], base, modes[-1], base, base, modes[-1]])
            for name in modes:
                self.assertEqual(t.layouts(name), t.layouts(base))

    def test_independent_measure_and_read(self):
        for stem, op in m.CASES:
            self.assertEqual(m.accounting(stem, op, False),
                             (320, 5, 10, 5, 5 if op == "line" else 0))
            rows, jobs, work, guards, extra = m.accounting(stem, op, True)
            self.assertEqual(rows, 4*sum(n for _, n in m.SHAPES))
            self.assertEqual(jobs, 36)
            self.assertEqual(work*32, rows)
            self.assertGreater(guards, jobs)
            self.assertEqual(extra, 20 if op == "line" else 0)

    def test_capabilities_and_rejected_sizes(self):
        self.assertEqual(len(t.LINE_PLANS), 98)
        q = Mock()
        common = ["Q4 "+k+" 1" for k in ("Q8", "JOINT", "BLOCK4", "EXPERT", "MIXER", "DECODE")]
        for name, (flag, anchor) in t.LINE_PLANS.items():
            caps = common.copy()
            if anchor != s.BASE:
                caps.append("Q4 STREAM 1")
            if anchor in t.DENSE_PLANS:
                caps.append("Q4 DENSE 1")
            q.ask.side_effect = [*caps, "ERROR Q4 command"]
            with self.assertRaises(ValueError):
                t.q8_selection(q, name)
            q.ask.side_effect = [*caps, "Q4 LINE 1"]
            self.assertEqual(t.q8_selection(q, name), (name,"mix4"))
            self.assertEqual(bool(t.line_size(name)), flag in ("co","car","nt-co","nt-car"))
        self.assertNotIn(call("Q4 PACK"), q.ask.call_args_list)
        for reply in ["Q4 LINE PACK 0", "Q4 LINE PACK 2233794561", "ERROR Q4 line memory"]:
            q.ask.side_effect = [reply]
            with self.assertRaises(ValueError):
                t.extra_panels(q,"co-x-tvfast",True)
        q.ask.side_effect = ["Q4 LINE INFO 2233794560"]
        self.assertEqual(t.extra_panels(q,"nt-car-x-tvfast",False),t.LINE_BYTES)
        q.ask.side_effect = ["Q4 SMP 2","Q4 MODE nt-ar-x-tvfast 2 0"]
        with self.assertRaises(ValueError):
            t.cpu_mode(q)

    def test_retained_control_is_not_compared_with_itself(self):
        for base in s.MODES[1:]:
            old = s.comparison_base(base, base)
            self.assertEqual(old, s.d.BASE if base == s.BASE else s.BASE)
            self.assertEqual(s.comparison_base(base, None), base)
            self.assertEqual(s.comparison_base(base, "ar-"+base), base)
            timed = [x.config[0] for x in s.schedule("dedup", base, base=old) if x.turn]
            self.assertEqual(timed, [old,base,base,old,base,old,old,base])

    def test_choose(self):
        modes = l.options(s.BASE)
        def stats(speed, improved=True):
            return dict(improved=improved, values=dict(tps=dict(median=speed)))
        results = {k: stats(9,False) for k in modes}
        self.assertEqual(l.choose(results, modes), s.BASE)
        results[modes[1]] = stats(10)
        results[modes[4]] = stats(9.991)
        self.assertEqual(l.choose(results, modes), modes[4])
        results[modes[-1]] = stats(10.1)
        self.assertEqual(l.choose(results, modes), modes[-1])


if __name__ == "__main__":
    unittest.main()

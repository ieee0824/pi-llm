"""Verify negotiated prerequisites, work, timing order and rejection paths."""
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock, call
sys.path.insert(0, str(Path(__file__).resolve().parent))
import micro_stride as a
from micro_stride import terminal as t


class TestStride(unittest.TestCase):
    def test_layout_and_capabilities(self):
        self.assertEqual(len(t.STRIDE_PLANS), 4*4*14)
        self.assertFalse(set(t.STRIDE_PLANS).intersection(t.LINE_PLANS))
        self.assertEqual(len(t.ALL_PLANS), len(set(t.ALL_PLANS)))
        for mode, anchor in t.STRIDE_PLANS.items():
            self.assertEqual(t.layouts(mode), t.layouts(anchor))
            self.assertEqual(t.line_size(mode), 0)
            tags = ["Q8","JOINT","BLOCK4","EXPERT","MIXER","DECODE"]
            router, expert, dense = t.layouts(mode)
            if router or expert or dense:
                tags.append("STREAM")
            if dense:
                tags.append("DENSE")
            if anchor in t.LINE_PLANS:
                tags.append("LINE")
            ok = ["Q4 "+tag+" 1" for tag in tags]
            q=Mock()
            q.ask.side_effect = [*ok, "ERROR Q4 command"]
            with self.assertRaises(ValueError):
                t.q8_selection(q, mode)
            self.assertEqual(q.ask.call_args_list[-1], call("Q4 STRIDE"))
            self.assertNotIn(call("Q4 PACK"), q.ask.call_args_list)
            q.ask.side_effect = [*ok, "Q4 STRIDE 1"]
            self.assertEqual(t.q8_selection(q, mode), (mode, "mix4"))
        for bad in ("q3-co-x-tvfast","qp-nt-car-du16-tvfast","q4-qs-x-tvfast",
                    "qs-x2-tvfast","q3-bc-w16-tvfast"):
            self.assertNotIn(bad, t.ALL_PLANS)

    def test_rows_and_rounds(self):
        warm, *orders = a.rounds()
        self.assertEqual(warm, a.NAMES)
        self.assertEqual(len(orders), 6)
        for x, y in zip(orders[::2],orders[1::2]):
            self.assertEqual(set(x), set(warm))
            self.assertEqual(x, y[::-1])
        for tag in a.NAMES[1:]:
            seed = tag == "qs-x"
            self.assertEqual(a.m.accounting(tag,"line",False,lite_rows=192,seeded=seed),
                             (960,5,30,5,10 if seed else 5))
            self.assertEqual(a.m.accounting(tag,"line",True,seeded=seed),
                             (181248,36,5664,188,40 if seed else 20))


if __name__ == "__main__":
    unittest.main()

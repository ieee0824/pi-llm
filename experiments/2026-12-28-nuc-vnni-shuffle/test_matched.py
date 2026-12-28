"""Protect the distinction between conditional widths, tasks and paired elapsed time."""
import itertools
import unittest
from unittest.mock import patch

import matched as m


def fake():
    answers=[]
    events=[]
    for port,mode,trial,q in itertools.product((m.T,m.S),m.MODES,(1,2),range(1,5)):
        # Each task has one width 1 and one width 2 event. The latter is
        # two milliseconds shorter under S and accepts its only guess.
        key=dict(trial=trial,port=port,draft=mode,task=q)
        a=50+q
        b=72 if port==m.T else 70
        answers.append(dict(key,n=4,w1=1,w2=1,w3=0,w4=0,decode=(a+b)/1e3,drift_ms=0))
        events.append(dict(key,start=0,end=1,width=1,hits=0,extra_heads=0,elapsed_ns=a*10**6))
        events.append(dict(key,start=1,end=3,width=2,hits=1,extra_heads=0,elapsed_ns=b*10**6))
    return answers,events


class Paired(unittest.TestCase):
    def test_alignment(self):
        with patch.object(m,"records",side_effect=fake()):
            rows=list(m.breakdown(list(m.gather(m.HERE))))
        by_width={r["width"]:r for r in rows if r["sample"]=="main"}
        self.assertEqual(by_width["all"]["pairs"],48)
        self.assertEqual(by_width["all"]["saved_ms"],48)
        self.assertEqual(by_width[1]["ratio"],1)
        self.assertAlmostEqual(by_width[2]["ratio"],72/70)
        self.assertAlmostEqual(by_width["all"]["ratio"],124.5/122.5)
        self.assertLess(by_width["all"]["loo_min"],by_width["all"]["loo_max"])

    def test_different_work_or_order(self):
        for field in ("start","extra_heads","width","elapsed_ns"):
            answers,events=fake()
            events[-1][field]+=10_000
            with patch.object(m,"records",side_effect=[answers,events]):
                with self.assertRaises(AssertionError):
                    list(m.gather(m.HERE))

    def test_limits(self):
        rows=list(m.limits())
        self.assertEqual(len(rows),16)
        pair=next(r for r in rows if r["loop"]=="zwordpf2" and r["core_ghz"]==3)
        self.assertEqual(pair["equal_gbps"],40)
        self.assertEqual(pair["weight_ms"],37.6672)
        self.assertEqual(pair["physical_cores"],2)


if __name__=="__main__":
    unittest.main()

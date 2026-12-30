"""Regression tests for stage selection and paired orders. No hardware."""
from pathlib import Path
import sys
import unittest

HERE = Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
import sustained as m


A = "nt-ar-fc-du16-tvfast"
B = "nt-ar-bc-du16-tvfast"
W = "nt-ar-bc-wu16-tvfast"


class Sustained(unittest.TestCase):
    def test_previous_winner_requires_both_inputs(self):
        prior = {k:dict(base=A,chosen=B,results={B:dict(improved=True)}) for k in m.t.CASES}
        self.assertEqual(m.confirmed(A,B,prior),(B,W))
        prior["park"]["results"][B]["improved"] = False
        self.assertEqual(m.confirmed(A,B,prior)[0],A)
        del prior["park"]
        with self.assertRaises(ValueError):
            m.confirmed(A,B,prior)

    def test_direct_comparison_is_counterbalanced(self):
        for labels,expected in [("ab","abba baab"), ("maw","mawwam awmmwa")]:
            tests=list(m.schedule("main",tuple(labels)))
            self.assertEqual(''.join(r.config[0] for r in tests if r.turn),
                             expected.replace(" ",""))
            current=None
            for row in tests:
                if row.case=="prime":
                    self.assertEqual(row.cache,"cold")
                    current=row.config
                else:
                    self.assertEqual(row.cache,"hit")
                    self.assertEqual(row.config,current)
            self.assertEqual([row.config[0] for row in tests if row.case=="main" and not row.turn],
                             list(labels))

    def test_no_win_if_the_expert_cost_increases(self):
        def item(cost):
            return dict(improved=True,values=dict(post_grouped_ms=dict(median=cost)))
        rows = {B:item(16),W:item(17)}
        self.assertEqual(m.choose(B,W,rows),B)
        rows[W]=item(15)
        self.assertEqual(m.choose(B,W,rows),W)
        rows[W]["improved"]=False
        self.assertEqual(m.choose(B,W,rows),B)

    def test_reaching_ten_and_gaining_ten_percent_are_separate(self):
        rows={k:dict(chosen=B,results={B:dict(gain_pct=12,wins=3,reached=False)})
              for k in m.CASES}
        self.assertEqual(m.final(B,W,rows),(B,False,True))
        for record in rows.values():
            record.update(chosen=W,relative_to_a=dict(improved=True))
            record["results"][W]=dict(reached=True)
        self.assertEqual(m.final(B,W,rows),(W,True,True))
        rows["cycling"]["relative_to_a"]["improved"]=False
        rows["cycling"]["results"][B]["gain_pct"]=8
        self.assertEqual(m.final(B,W,rows),(B,False,False))


if __name__=="__main__":
    unittest.main()

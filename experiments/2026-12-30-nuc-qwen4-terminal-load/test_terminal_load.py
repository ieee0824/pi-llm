"""No connection to the guest."""
from pathlib import Path
import sys
import unittest
from unittest.mock import patch

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
import terminal_load as t
import audit_prompts as a
import terminal_report as report
import same_questions as same


class TerminalLoad(unittest.TestCase):
    def test_answer_order_and_priming(self):
        rows=list(t.schedule())
        self.assertEqual(len(rows),25)
        self.assertEqual(rows[0],(0,0,"counts"))
        for turn,keys in enumerate(("cbcbcb","bcbcbc","bcbcbc","cbcbcb"),1):
            self.assertEqual([s for n,s,k in rows if n==turn],list(range(1,7)))
            self.assertEqual("".join(k[0] for n,s,k in rows if n==turn),keys)

    def test_original_prompts_controlled_order_and_no_primer(self):
        order=list(same.schedule())
        self.assertEqual([(n,s) for n,s,_ in order],
                         [(n,s) for n in (1,2,3,4) for s in (1,2)])
        self.assertEqual("".join(k[0] for n,s,k in order),"bccbcbbc")
        self.assertEqual(tuple(same.previous.CASES),same.KEYS)

    def test_unexpected_break_or_overlap_fails(self):
        refs={k:dict(tokens=[[1,2,"a","b"]]*128,eog=False,input=[8]) for k in same.KEYS}
        with patch.object(t,"replay"),patch.object(t.q8,"read_rows") as read:
            def generate():
                return [dict(**refs[k],turn=n,slot=s,case=k,limit=128,
                             total_s=14.,received_s=[(j+1)/10 for j in range(128)],
                             start=15.*i,end=15.*i+14.) for i,(n,s,k) in enumerate(same.schedule())]
            read.return_value=generate()
            self.assertEqual(len(same.validate(HERE,refs)),8)
            for delta in (-2.,59.):
                read.return_value=generate()
                read.return_value[-1]["start"]+=delta
                read.return_value[-1]["end"]+=delta
                with self.assertRaises(ValueError):
                    same.validate(HERE,refs)

    def test_fresh_cases_share_only_the_expected_header(self):
        self.assertEqual(tuple(a.CASES),a.KEYS)
        self.assertEqual(len({p[1] for p in a.CASES.values()}),2)
        self.assertEqual([trial.case for trial in a.checks()],
                         ["prime",*a.KEYS,"prime",*a.KEYS])

    def test_changing_token_bits_or_render_time_fails(self):
        row=dict(turn=1,slot=2,case="books",limit=128,input=[7],
                 tokens=[[1,2,"a","b"],[1,2,"b","c"]],eog=False,
                 total_s=1.5,received_s=[1.1,1.2],start=4,end=6)
        item=(1,2,"books")
        self.assertAlmostEqual(t.check_response(row,row,item)["tps"],10.)
        for bad in (dict(tokens=[[1,2,"a","a"],row["tokens"][1]]),dict(slot=1),
                    dict(eog=True), dict(input=[8]), dict(total_s=3.), dict(end=3.8),
                    dict(received_s=[1.1,1.1])):
            with self.assertRaises(ValueError):
                t.check_response({**row,**bad},row,item)

    def test_10_requires_three_runs_and_no_rounding(self):
        self.assertTrue(report.ten([9.8,10.,10.,10.]))
        self.assertFalse(report.ten([9.98,9.9999,10.1,10.5]))
        self.assertFalse(report.ten([10.5]*3))

    def test_order_pairs_by_prompt_before_comparing(self):
        rows=[dict(turn=n,slot=s,case=k,tps=10*n+s) for n,s,k in list(t.schedule())[1:]]
        groups=report.matrix(rows)
        self.assertEqual(groups["counts",1],[11,22,32,41])
        self.assertEqual(groups["books",3],[16,25,35,46])
        with self.assertRaises(ValueError):
            report.matrix([rows[1],rows[0],*rows[2:]])

    def test_rate_and_sign_both_required(self):
        for first,last,expected in (
                ([103,103,103,90],[100]*4,(3,True,False)),
                ([97,97,97,107],[100]*4,(1,False,True)),
                ([100,100,106,107],[100]*4,(2,False,False)),
                ([101]*4,[100]*4,(4,False,False))):
            self.assertEqual(report.compare(first,last)[1:],expected)


if __name__=="__main__":
    unittest.main()

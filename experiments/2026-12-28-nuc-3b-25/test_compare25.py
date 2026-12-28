"""Replay previously recorded data and reject deliberate telemetry corruptions."""
import unittest
import dataclasses

import bounds
import breakdown
import compare25 as c
import decisions as d
import measure as m

EOS = 151645


class Replay(unittest.TestCase):
    def test_history(self):
        qs,limit,refs=m.question_set("history")
        allrows=[]
        for trial in (1,2):
            text=(m.PORTS/f"board/history/history-{trial}-{m.K4}-mix.log").read_text()
            tasks=qs[::3-trial*2]
            frames=list(m.b.frames(text))
            self.assertEqual(frames,[refs[t] for t,_,_ in tasks])
            allrows.extend(m.decode(text,tasks,m.K4,"mix",m.OLD,limit,trial))
        result=c.summary(allrows)
        self.assertEqual((result["continued"],result["output_continued"],result["passes"]),(948,924,648))
        self.assertEqual(result["decode_s"],48.106104)
        self.assertAlmostEqual(result["pps"],19.706439)
        self.assertEqual(c.pairing(allrows,allrows)["both"],1)
        bad=[dict(r) for r in allrows]
        bad[0]["digest"]="different bits"
        with self.assertRaises(AssertionError):
            c.pairing(allrows,bad)

    def test_counters(self):
        text=(m.HERE/"baseline/copy-1-1.log").read_text()
        tasks=m.b.prompts("dev")
        def check(s):
            return m.decode(s,tasks,m.K4,"mix",m.OLD,128,1)
        self.assertEqual(len(check(text)),4)
        for old,new in (("DRAFT 1 80","DRAFT 1 80 blend"),("PORTS mix 8","PORTS mix 9"),
                        ("AVX2 50197","AVX2 50196"),("STATS 14 12 4774 0","STATS 14 12 4774 1"),
                        ("PREFIX 0","PREFIX 1"),("DETACHED","BYE")):
            self.assertIn(old,text)
            with self.assertRaises(AssertionError):
                check(text.replace(old,new,1))

    def test_shadow_expectations(self):
        text=(m.HERE/"baseline/copy-1-1.log").read_text()
        qs=m.b.prompts("dev")
        def check(s):
            return m.decode(s,qs,m.K4,"mix",m.OLD,128,1,shadow=True)
        # Only exercise the parser here. The live path enables shadow for VNNI only.
        single=text.split("> INPUT ",2)[:2]
        first="> INPUT ".join(single)+"\n> DETACHED\n"
        qs=qs[:1]
        with self.assertRaises(AssertionError):
            check(first)
        expected=m.BODY*(186+34-12+14-1)+151936*(34-12+14)
        stamped=first+f"SHADOW on\nCHECKED {expected}\nSHADOW off\n"
        self.assertEqual(check(stamped)[0]["checked"],expected)
        with self.assertRaises(AssertionError):
            check(stamped.replace(str(expected),str(expected-1)))

    def test_budget_counts_eos_separately(self):
        record = dict(port="mix", draft=m.OLD, kernel=m.K4, trial="1",
                      continued=100, output_continued=98, passes=70, hits=30,
                      single=30, double=40, decode_s=4., pps=25., output_ps=24.5,
                      logical_GBs=round(70*m.MATRIX_BYTES/4.e9,5))
        row, = breakdown.per_pass([record])
        self.assertEqual(row["spare_s"],0)
        self.assertEqual(row["spare_s_output"],-.08)
        self.assertAlmostEqual(row["need_GBs"],record["logical_GBs"],4)
        self.assertGreater(row["need_GBs_output"],row["need_GBs"])
        with self.assertRaises(AssertionError):
            list(breakdown.per_pass([dict(record,hits=29)]))

    def test_dev_and_limits(self):
        self.assertEqual(m.csv_text(d.strategies()),(m.HERE/"projected.csv").read_text())
        self.assertEqual(m.csv_text(bounds.table()),(m.HERE/"bounds.csv").read_text())
        seq=[d.Choice(1,1,d.SKIP,0,d.SKIP,0)]*128
        self.assertEqual(d.simulate(seq,"copy",80),(1,63,63))
        self.assertEqual(d.simulate(seq,"single",100),(127,0,0))
        stop = dataclasses.replace(seq[0], token=EOS)
        smaller = seq[:3] + [stop]
        self.assertEqual(d.simulate(smaller,"copy",80),(0,2,1))
        # The previous pair already consumed one future output. There is
        # no second proposal at the next slot when that slot has been used.
        self.assertEqual(bounds.opt(smaller,5,6,"perfect"),(11,1,1))
        self.assertEqual(bounds.opt(smaller,5,11,"perfect"),(15,3,0))

    def test_policy_selection(self):
        rows,choices=c.choices(d.T1,d.T2)
        self.assertEqual(len(rows),41)
        self.assertEqual(choices,[m.OLD,"1:50","1:50:head","1:50:prefer","1:50:blend"])
        self.assertEqual(len(list(m.b.micro.order(("stock",*m.PORTS_ALL)))),360)

    def test_shadow_prompt(self):
        tasks,limit,ref=m.question_set("shadow")
        self.assertEqual(len(tasks[0][2]),44)
        self.assertEqual(len(ref[1]),limit+2)
        self.assertEqual(ref[1][-1],"DONE limit")


if __name__=="__main__":
    unittest.main()

from types import SimpleNamespace
import unittest
import project_layers as analysis
from decisions import Choice

CFG=(42,"M")


class Layers(unittest.TestCase):
    def test_causal(self):
        def evaluate(seq,limit,proposal,copy):
            inputs = [Choice(t, copy if i==0 else analysis.p.SKIP, analysis.p.SKIP, 0, analysis.p.SKIP, 0)
                      for i,t in enumerate(seq)]
            data = {(1,i):{CFG:proposal if i == 0 else analysis.p.EMPTY} for i in range(len(seq)-1)}
            return analysis.walk(1,inputs,data,CFG,50,limit)
        self.assertEqual(evaluate([1,2,3],3,(2,.5),4), (0,1,1,1))
        self.assertEqual(evaluate([1,2,3],3,(2,.49),4), (1,1,0,1))
        self.assertEqual(evaluate([1,2,3],3,analysis.p.EMPTY,2), (0,1,1,1))
        self.assertEqual(evaluate([1,151645],3,(2,.9),2), (0,1,0,1))
        self.assertEqual(evaluate([1,2],2,(2,.9),2), (1,0,0,0))

    def test_expenses(self):
        for mode,fee in zip("FEMDZC",[0,.15,.15,.15,.45,1.25],strict=True):
            base,extra = analysis.costs(mode,(1,2,1,2))
            self.assertEqual(base,analysis.T1+2*analysis.T2)
            self.assertAlmostEqual(extra,fee)

    def test_control(self):
        seqs = analysis.p.load()
        heads = analysis.p.read_heads(seqs)
        fake = {k:dict.fromkeys(analysis.CONFIGS, v[0]) for k,v in heads.items()}
        rows, per = analysis.analyze(seqs,fake)
        self.assertEqual((len(rows),len(per)),(108,1080))
        self.assertTrue(all(r["free_pps"] == 23.094306 for r in rows if r["cut"]==50))
        self.assertTrue(all(r["control"]<1 for r in rows if r["mode"]!="F"))

    def test_archived(self):
        seqs = analysis.p.load()
        path = analysis.HERE/"layers.log"
        data = analysis.load_rows(seqs,path)
        rows, _ = analysis.analyze(seqs,data)
        self.assertTrue(all(r["passes"] + r["hits"]==707 and r["double_pps"]<=r["pps"]<=r["free_pps"]
                            for r in rows))
        modified = path.read_text().replace("ROW 1 0 12669 ", "ROW 1 0 12670 ",1)
        with self.assertRaises(AssertionError):
            analysis.load_rows(seqs,SimpleNamespace(read_text=lambda:modified))


if __name__=="__main__":
    unittest.main()

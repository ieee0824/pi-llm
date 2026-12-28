import unittest
from types import SimpleNamespace

import evaluate as e
from decisions import Choice

NONE = e.p.EMPTY


class TestReplay(unittest.TestCase):
    def test_admission(self):
        self.assertEqual(e.choose("higher", 50, (7,.5), (8,.5), 9), 7)
        self.assertEqual(e.choose("agree", 0, (7,.5), (8,.5), 9), 9)
        self.assertEqual(e.choose("agree", 0, (7,.3), (7,.31), 9), 7)
        self.assertEqual(e.choose("agree", 0, (7,.6), (8,.8), 9), 8)
        self.assertEqual(e.choose("agree", 0, NONE, NONE, 9), 9)
        self.assertEqual(e.choose("replace", 50, (7,.8), NONE, 9), 9)

    def test_boundaries(self):
        cfg = (42,1)
        def evaluate(pred, seq, limit):
            tokens = [Choice(t, e.p.SKIP, e.p.SKIP, 0, e.p.SKIP, 0) for t in seq]
            heads = {(1,0): {}, (1,1): {}, (1,2): {None:NONE, cfg:pred}, (1,3): {None:NONE, cfg:NONE}}
            return e.walk(1,tokens,heads,cfg,"replace",50,limit)
        self.assertEqual(evaluate((4,.8), [1,2,3,4,5], 5), (2,1,1,1))
        self.assertEqual(evaluate((4,.8), [1,2,3,7,5], 5), (3,1,0,1))
        self.assertEqual(evaluate((4,.8), [1,2,3,4], 4), (3,0,0,0))
        self.assertEqual(evaluate((4,.8), [1,2,3,151645], 5), (2,1,0,1))
        self.assertEqual(evaluate(NONE, [1,2,3,4,5], 6), (4,0,0,2))
        self.assertEqual(e.cost((4,0,0,2), .9), 4*e.COSTS[0]+1.8)

    def test_all_original_predictions(self):
        seqs = e.p.load()
        path = e.HERE/"history.log"
        heads = e.read(seqs,path)
        rows, detail = e.run(seqs,heads)
        self.assertEqual((len(rows),len(detail)),(115,1150))
        self.assertEqual(rows[0]["pps"],23.094306)
        self.assertTrue(all(r["hits"] <= r["w2"] and r["passes"]+r["hits"] == 707 for r in rows))
        self.assertTrue(all(r["double_pps"] <= r["pps"] <= r["free_pps"] for r in rows))
        bad = path.read_text().replace("ROW 1 0 12669 ", "ROW 1 0 12670 ",1)
        with self.assertRaises(AssertionError):
            e.read(seqs,SimpleNamespace(read_text=lambda:bad))


if __name__ == "__main__":
    unittest.main()

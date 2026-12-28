import itertools
import unittest

from cutoff import BASE, NONE, choose, cost, oracle, p, prices, select, walk

EMPTY=(NONE,0.)


class TestCutoff(unittest.TestCase):
    def test_boundaries_and_priority(self):
        row=(8,(2,p.f32(.57)),(9,p.f32(.31)))
        self.assertEqual(choose(row,"copy",57),8)
        self.assertEqual(choose(row,"prefer",57),2)
        self.assertEqual(choose(row,"prefer",58),8)
        self.assertEqual(choose(row,"head",58),NONE)
        self.assertEqual(choose(row,"blend",31),9)
        self.assertEqual(choose(row,"blend",32),NONE)
        self.assertEqual(choose((NONE,EMPTY,EMPTY),"prefer",1),NONE)
        self.assertEqual(choose(row,"head",1),2)

    def test_room_and_eos(self):
        row=(NONE,(2,1.),EMPTY)
        self.assertEqual(walk([1,2],[row],BASE,2),(1,0,0))
        self.assertEqual(walk([1,151645],[row],BASE,128),(0,1,0))
        self.assertEqual(walk([1,2,151645],[row],BASE,3),(0,1,1))
        self.assertEqual(walk([1,2,3,151645],[row]*3,BASE,4),(1,1,1))

    def test_oracle_against_exhaustive_enumeration(self):
        for n in range(2,9):
            for bits in itertools.product((False,True),repeat=n-2):
                tokens=list(range(n))
                rows=[(NONE,(i+1 if good else 55,.02),EMPTY) for i,good in enumerate(bits)]
                chosen=oracle(tokens,rows,"head-copy",(5,7))
                possible=[sum(v) for v in itertools.product((0,1),repeat=len(bits))
                          if not any(x and y for x,y in zip(v,v[1:]))
                          and all(not a or b for a,b in zip(v,bits))]
                self.assertEqual(chosen[1],max(possible))
                self.assertEqual(sum(chosen),n-1)
                self.assertLessEqual(cost(oracle(tokens,rows,"perfect",(5,7)),(5,7)),cost(chosen,(5,7)))

    def test_selection(self):
        cases={k:{1:(1,0,0),2:(2,0,0)} for k in [("copy",50),("prefer",51),("prefer",49),BASE]}
        cases[BASE][2]=(0,1,1)
        self.assertEqual(select(cases,[1],(5,7)),BASE)
        self.assertEqual(select(cases,[1,2],(5,7)),BASE)
        del cases[BASE]
        self.assertEqual(select(cases,[1],(5,7)),("prefer",49))
        self.assertEqual(len(list(prices())),5)


if __name__=="__main__":
    unittest.main()

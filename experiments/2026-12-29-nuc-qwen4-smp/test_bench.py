"""Offline checks for the paired comparison and the per-CPU accounting."""
import copy
from pathlib import Path
import sys
import tempfile
import unittest

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from bench import CONFIGS, originals, match, schedule, questions, validate_stats
from analyze import check_answer, pair, profile, summarize, Replay
from probes import stats


class Tests(unittest.TestCase):
    def setUp(self):
        self.known=originals()
        self.r=copy.deepcopy(self.known["next"])
        self.r.update(mode="experts",width=4,hz=3000000000,audit=True,iteration=0,
                      stats=dict(ids=[0,2,3,1],work=[501,500,500,500],jobs=13,
                                 ticks=[0,100,20,10,100,20,10],total=300,
                                 entered=[3,4,4,6],restored=[3,4,4,6],
                                 routes="3"*64,logits="c"*64),calls=17)

    def test_unique_configs_and_reverse_orders(self):
        order=list(schedule("speed"))
        n=len(CONFIGS)
        self.assertEqual((len(order),len(set(CONFIGS))),(56,14))
        groups=[[spec[1:3] for spec in order[i*n:(i+1)*n]] for i in range(4)]
        self.assertEqual(groups[0],groups[1][::-1])
        self.assertEqual(groups[2],groups[3][::-1])
        for i,group in enumerate(groups):
            self.assertEqual(set(group),set(CONFIGS))
            for item in order[i*n:(i+1)*n]:
                self.assertEqual((item[0],item[3],item[4]),("twice",False,i+1))
        self.assertEqual(len(list(schedule("check"))),22)

    def test_confirm_isolated(self):
        for phase in ("check","speed","equiv","long","panels","gates","scale","long-final"):
            self.assertFalse(any(row[0] in ("spring","clamp") for row in schedule(phase)))
        self.assertEqual(list(schedule("confirm","pall")),[
            ("spring","base",1,True,0),("spring","pall",4,True,0),
            ("clamp","pall",4,True,0),("clamp","base",1,True,0)])
        with self.assertRaises(ValueError):
            list(schedule("confirm","base"))

    def test_equiv_and_selected_stages(self):
        self.assertEqual(list(schedule("equiv")), [("twice", *c, True, 0) for c in CONFIGS])
        self.assertEqual(list(schedule("long-final","pfast")),
                         [("long","pfast",4,i==0,i) for i in range(5)])
        scale=list(schedule("scale","pfast"))
        self.assertEqual(len(scale),20)
        self.assertEqual(scale[:4],[("twice","base",1,True,0)]+
                         [("twice","pfast",w,True,0) for w in (1,2,4)])
        for i in range(1,5):
            self.assertEqual({x[1:3] for x in scale if x[4]==i},
                             {x[1:3] for x in scale[:4]})
        serving=list(schedule("serving","pfast"))
        order=["base","pfast","pfast","base","pfast","base","base","pfast"]
        self.assertEqual([x[1] for x in serving[:8]], order)
        self.assertEqual([x[1] for x in serving[8:]],["pfast" if name=="base" else "base" for name in order])
        self.assertTrue(all(not x[3] for x in serving))
        rows=[{**self.r,"case":c,"mode":m,"width":w,"audit":v,"iteration":i}
              for c,m,w,v,i in serving]
        result=summarize(rows)["by_case"]
        self.assertEqual(set(result),{"clamp","spring"})
        for item in result.values():
            self.assertEqual(item["by_mode"]["pfast-4"]["timing"]["total_s"]["n"],4)
            self.assertIn("base-1/pfast-4",item["comparisons"])

    def test_panel_comparisons(self):
        for stage,n in (("panels",6),("gates",11)):
            plan=list(schedule(stage,"pall"))
            self.assertEqual(len(plan),n*5+1)
            self.assertEqual(plan[0],("twice","base",1,True,0))
            self.assertEqual(sum(row[3] for row in plan),n+1)
            self.assertEqual([row[4] for row in plan[n+1:]],
                             [i for i in [1,2,3,4] for _ in range(n)])
            for i in range(1,5):
                self.assertEqual(set(row[1:3] for row in plan[1:n+1]),
                                 set(row[1:3] for row in plan if row[4]==i))

    def test_long_prompt_shape(self):
        ids,limit=questions("long",self.known)["long"]
        self.assertEqual((len(ids),limit),(256,8))
        self.assertEqual(ids[:16]+ids[-24:],self.known["twice"]["input"])
        plan=list(schedule("long"))
        self.assertEqual(len(plan),11)
        self.assertEqual([r[1] for r in plan[3:]], ["no-kv","experts","experts","no-kv",
                                                           "experts","no-kv","no-kv","experts"])
        self.assertTrue(all(r[3] == (i<3) for i,r in enumerate(plan)))

    def test_wire_counters(self):
        line=("ids=[0,2,3,1] jobs=13 work=[501,500,500,500] entered=[3,4,4,6] "
              "restored=[3,4,4,6] ticks=[0,100,20,10,100,20,10] total=300 "
              "logits="+"c"*64+" routes="+"3"*64)
        self.assertEqual(stats(line,4,True),self.r["stats"])
        for item in (line+" extra=0",line.replace("2,3,1","2,3,3"),
                     line.replace("total=300","total=3"),line[:-1],
                     line.replace("entered=[3","entered=[0")):
            with self.assertRaises(ValueError):
                stats(item,4,True)
        with self.assertRaises(ValueError):
            stats(line,2,True)
        with self.assertRaises(ValueError):
            stats(line,4,False)

    def test_page_counters_are_separate(self):
        line=("ids=[0,2,3,1] jobs=5 work=[20,20,20,20] entered=[76,76,78,78] "
              "restored=[76,76,78,78] ticks=[0,100,20,0,0,0,0] total=0")
        self.assertEqual(stats(line,4,pages=True)["total"],0)
        with self.assertRaises(ValueError):
            stats(line,4)
        with self.assertRaises(ValueError):
            stats(line.replace("100,20","100,0"),4,pages=True)

    def test_routes_and_logits_independent_of_printed_text(self):
        match(self.r,self.r)
        for key in ("routes","logits"):
            r=copy.deepcopy(self.r)
            r["stats"][key]="a"*64
            with self.assertRaisesRegex(ValueError,key):
                match(r,self.r)
        for key in ("sha256","limit","input","tokens","eog"):
            with self.assertRaisesRegex(ValueError,key):
                match({**self.r,key:None},self.r)

    def test_grouped_ticks(self):
        check_answer(self.r)
        validate_stats({**self.r,"mode":"pall"})
        for name in ("pfast","pgates","hc","gates","silu","fast","p8fast","p16fast"):
            validate_stats({**self.r,"mode":name})
        for name in ("quant","prows","rows","rfast"):
            with self.assertRaisesRegex(ValueError,"standalone Q4"):
                validate_stats({**self.r,"mode":name})
        self.r["stats"]["ticks"]=[1,100,20,10,0,20,10]
        validate_stats({**self.r,"mode":"prows"})
        with self.assertRaises(ValueError):
            validate_stats(self.r)

    def test_accounting_or_time_error(self):
        for field,value in [("calls",15),("tps",0.0),("eog",True),("first_s",-1)]:
            with self.assertRaises(ValueError):
                check_answer({**self.r,field:value})
        for key,value in [("work",[2,0,2,2]),("jobs",0),("total",0)]:
            with self.assertRaises(ValueError):
                validate_stats({**self.r,"stats":{**self.r["stats"],key:value}})

    def test_profile_does_not_double_count(self):
        p=profile(self.r)
        self.assertAlmostEqual(sum(p.values()),1000*300/3000000000/3)
        self.assertAlmostEqual(p["other"]/sum(p.values()),40/300)
        self.assertFalse(summarize([self.r])["by_mode"])

    def test_faster_pair_per_round(self):
        a=[{**self.r,"iteration":i} for i in range(4)]
        b=[{**r,"first_s":r["first_s"]/2,"tps":r["tps"]*2,
            "predictions_per_s":r["predictions_per_s"]*2} for r in a]
        scores=pair(a,b)
        self.assertEqual(scores["first_s"]["improvement_pct"],50.)
        self.assertEqual(scores["tps"]["improvement_pct"],100.)
        self.assertEqual(scores["tps"]["wins"],4)
        self.assertEqual(scores["predictions_per_s"]["wins"],4)
        self.assertEqual(scores["predictions_per_s"]["improvement_pct"],100.)
        with self.assertRaises(ValueError):
            pair(a,b[::-1])

    def test_ack_is_mandatory(self):
        with tempfile.TemporaryDirectory() as td:
            path=Path(td)/"wire"
            for extra in ("", "DETACHED\nextra\n"):
                path.write_text("> DETACH\n"+extra)
                with self.assertRaises(ValueError):
                    Replay(path).end()


if __name__=="__main__":
    unittest.main()

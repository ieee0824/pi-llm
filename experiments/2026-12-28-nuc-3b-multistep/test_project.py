"""Check causality, rejected continuations, limits and timing accounting."""
from collections import Counter
import arrivals
import ceiling
import calibrate as c
import step_board as sb
import unittest

import project as p
from widths import parse, PREV, OPTIONS, WIDTHS, m


class Project(unittest.TestCase):
    def test_causal_lookup(self):
        index = {(1,2):Counter({5:1,3:1}), (9,1,2):Counter({8:1})}
        self.assertEqual(p.select([1,2],index),(3,p.f32(1/3)))
        self.assertEqual(p.select([9,1,2],index),(8,.5))
        self.assertEqual(p.select([1,2,3,1,2]),(3,.5))
        self.assertEqual(p.select([1,2,151645,1,2]),p.EMPTY)
        self.assertFalse(any(151645 in key for key, _ in p.followers([1,2,151645,1,2,3])))

    def test_rejection_is_prefix_only(self):
        config=p.Config("dep",0,50,50)
        opts={(1,0):p.Proposal(2,.7,(3,.5),(4,.8))}
        def replay(ids):
            return p.walk(1,ids,opts,config)
        self.assertEqual(replay([1,2,3,4,5]),(0,0,0,1,1,1,1,2))
        self.assertEqual(replay([1,9,3,4,5]),(3,0,0,1,0,0,0,2))
        self.assertEqual(replay([1,2,8,4,5]),(2,0,0,1,1,0,0,2))
        self.assertEqual(replay([1,2,3,151645]),(0,0,0,1,1,1,0,2))
        self.assertEqual(replay([1,151645]),(0,0,0,1,0,0,0,2))

    def test_cap_and_cost(self):
        config=p.Config("dep",0,50,50)
        opts={(1,0):p.Proposal(2,.7,(3,.5),(4,.8))}
        for n in range(2,6):
            r=p.walk(1,list(range(1,n+1)),opts,config,limit=n)
            self.assertEqual(r[n-2],1)
            self.assertEqual(sum(r[:4]),1)
            self.assertEqual(r[-1],max(n-3,0))
        # Rejecting an extra head on confidence still has a cost.
        row=p.walk(1,[1,2,3,4],opts,p.Config("dep",0,60,0))
        self.assertEqual(row,(1,1,0,0,1,0,0,1))
        self.assertEqual(p.elapsed(row,[50,60,80,90],.5),110.5)
        row=p.walk(1,[1,2,3,4],opts,p.Config("dep",80,50,0))
        self.assertEqual(row[-1],0)

    def test_old_firmware_layout(self):
        tasks,limit,ref=m.question_set("kernels")
        for trial,direction in enumerate((1,-1),1):
            for draft,want in zip(OPTIONS,((298,0,0,0),(123,100,0,0),(123,79,18,0),(123,79,0,16)),strict=True):
                if draft==m.ONE:
                    text=(PREV/f"board/controls/{trial}-4-zwordpf-1-100-single.log").read_text()
                    answers=parse(text,tasks[::direction],ref,trial,draft)
                else:
                    text=(PREV/f"baseline/copy-{trial}-{draft[0]}.log").read_text()
                    answers=parse(text,tasks[::direction],ref,trial,draft,port="mix",state=False)
                self.assertEqual(tuple(sum(r[k] for r in answers) for k in WIDTHS),want)
                seqs = p.load()
                prompts = {i:ids for i,_,ids in tasks}
                for row in answers:
                    q = row["task"]
                    depth = 0 if draft==m.ONE else int(draft[0])
                    spans = list(arrivals.bursts(prompts[q],seqs[q],depth,limit))
                    self.assertEqual(sum(stop-i-1 for i,stop,w in spans),row["hits"])
                    for n,name in enumerate(WIDTHS,1):
                        self.assertEqual(sum(w==n for i,stop,w in spans),row[name])
        with self.assertRaises(AssertionError):
            parse(text.replace("PORTS mix","PORTS zword",1),tasks[::-1],ref,2,"3:80",port="mix",state=False)

    def test_step_summary_and_triplet_counts(self):
        tasks,limit,refs=sb.prompts("policy")
        rows=[]
        for trial in (1,2):
            text=(PREV/f"board/policy/{trial}-4-zwordpf-1-50-prefer.log").read_text()
            rows+=sb.parse(text,tasks[::3-2*trial],limit,refs,trial,*sb.CONTROL,False)
        report=sb.summary(rows)
        self.assertEqual(report["hits"],470)
        self.assertEqual(report["passes"],944)
        self.assertEqual(report["pps"],22.917323)
        self.assertEqual(sb.prompts("shadow")[1],32)
        # 7 no-reuse prompt positions (4+3), initial head, then
        # 1+2+3+4 positions, six guesses and three hits.
        body, head = m.audit.BODY,m.audit.HEAD
        unit=body+head
        r=dict(inputs=7,reuse=0,n=8,proposed=6,hits=3)
        panels=[head+unit,unit,body+unit,body+unit]
        for port in (sb.TRIPLE,sb.SWAP):
            self.assertEqual(sb.counts(r,panels,3,port),dict(w1=1,w2=1,w3=1,w4=1))
        for err in (panels[:-1], [*panels[:2],panels[2]+1,panels[3]],panels+[123]):
            with self.assertRaises((ValueError,AssertionError)):
                sb.counts(r,err,3,sb.TRIPLE)
        with self.assertRaises(AssertionError):
            sb.counts(r,panels,2,sb.TRIPLE)

    def test_verified_optimum(self):
        # A cheap middle match may prevent taking two flanking matches.
        opts = {0:[((2,),0.),((2,3),.5)],1:[((3,),0.)],2:[((4,),0.)]}
        costs = [50,60,85,107]
        self.assertEqual(ceiling.solve([1,2,3,4,9],opts,3,costs),(120.,0,2,0,0,0.))
        self.assertEqual(ceiling.solve([1,2,3,4],opts,3,costs),(85.5,0,0,1,0,.5))
        self.assertEqual(ceiling.solve([1,2,3,4],opts,1,costs),(110.,1,1,0,0,0.))
        self.assertEqual(ceiling.solve([1,8,9],opts,3,costs),(100.,2,0,0,0,0.))
        self.assertEqual(ceiling.solve([1,2],opts,3,costs),(50.,1,0,0,0,0.))

    def test_dev_offers_and_arrivals(self):
        tasks,limit,refs = sb.prompts("dev")
        for trial,order in ((1,tasks),(2,tasks[::-1])):
            for draft in (m.ONE,"2:80"):
                path=p.HERE/"widths"/(str(trial)+"-"+draft.replace(":","-")+".log")
                rows=sb.parse(path.read_text(),order,limit,refs,trial,sb.PORT,draft,False)
                records=list(c.events(order,rows,path.with_suffix(".times")))
                self.assertEqual(sum(r["width"]==3 for r in records),0 if draft==m.ONE else 18)
                for r in rows:
                    self.assertLess(abs(r["drift_ms"]),1)
        for k,d in c.DEV:
            if d in (m.ONE, "2:80"):
                continue
            self.assertEqual(c.name(*c.config(d)),d)
            for q,_,ids in tasks:
                path=c.predict(q,d,ids)
                self.assertEqual(path[0][0],0)
                self.assertEqual(path[-1][1],len(c.load()[0][q])-1)
                self.assertTrue(all(1<=b-a<=w<=int(d[0])+1 for a,b,w,_ in path))
                self.assertTrue(all(a[1]==b[0] for a,b in zip(path,path[1:])))

    def test_measured_cost_adjustment(self):
        bursts=[dict(port=k,draft=c.WIDE,width=w,trial=t,hits=0,extra_heads=2,
                     elapsed_ns=(50+10*w+1)*1000000)
                for k in c.PORTS for w in (1,2,3,4) for t in (1,2)]
        fitted=list(c.fit(bursts))
        self.assertEqual([r["estimated_ms"] for r in fitted],[60,70,80,90]*2)
        for r in bursts:
            r["trial"]=2
        with self.assertRaises(AssertionError):
            list(c.fit(bursts))

    def test_forecast_snapshot(self):
        path = p.HERE/"forecasts.csv"
        if not path.is_file():
            self.skipTest("run after all heads are available")
        rows=p.forecast()
        self.assertEqual(len(rows),1801)
        self.assertEqual((rows[0]["w1"],rows[0]["w2"],rows[0]["hit1"]),(149,323,235))
        for r in rows:
            self.assertEqual(r["continued"],sum(r[k] for k in ("passes","hit1","hit2","hit3")))
            self.assertGreaterEqual(r["free"],r["estimated_pps"])
            self.assertGreaterEqual(r["estimated_pps"],r["costly"])
            if r["w3"]==0:
                self.assertEqual(r["fused_guess"],r["direct_mean"])
            if r["mode"] in ("train","history","base"):
                self.assertEqual(r["extra_heads"],0)
        self.assertEqual(m.csv_text(rows),path.read_text())


if __name__ == "__main__":
    unittest.main()

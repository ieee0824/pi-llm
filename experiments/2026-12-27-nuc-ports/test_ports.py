"""Offline fixtures. No sockets, hardware, generated programs, or model uploads."""
import csv
import hashlib
import io
from contextlib import redirect_stdout,redirect_stderr
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

import audit_ports as a
import ports_board as b
import compare
import projection
from check_runs import BODY as BODY_ROWS, rate_ok


def synthetic(qs,k,p,trial,archived,prior_stats=None):
    lines=["REUSE 1","KERNEL "+k]
    if k!=a.UNFUSED and p!="default":
        lines+=["PORT "+p]
    if k in a.GUIDE_MODE:
        lines+=["DRAFT 1 80"]
    lines+=[f"MODEL {a.MODEL} {k}"]*2
    width=dict(A=0,B=3,C=4)[a.GUIDE_MODE.get(k,"A")]
    prev=[]
    for i,_,ids in qs:
        prefix=a.preflight.audit.common(prev,ids)
        wire=archived[i-1] if archived else ["INPUT "+" ".join(map(str,ids)),
            "TOKEN 16 17 3f800000 00000000 31","TOKEN 17 18 3f800000 00000000 32",
            "TOKEN 151645 17 3f800000 00000000 -","DONE eos"]
        n=len(wire)-2
        assert wire[0]=="INPUT "+" ".join(map(str,ids))
        lines+=[wire[0],"PREFIX "+str(prefix),*wire[1:]]
        rate=3 if p=="fold" else 2
        sec=(n-1)/rate
        lines += [f"NUC timing inputs={len(ids)} reused={prefix} predictions={n} first_s=1 decode_s={sec:.6f} predictions_per_s={rate}",
                  f"NUC request first_s=1.02 total_s={1.02+sec:.6f}"]
        guesses=hits=int(k in a.GUIDE_MODE)
        if prior_stats:
            guesses,hits=prior_stats[i-1]
        heads=n-hits
        batches=(len(ids)-prefix+15)//16+heads-1
        jobs=(5 if k==a.UNFUSED else 4)*36*batches+heads
        rows=BODY_ROWS*batches+151936*heads
        assign=64*jobs
        pool=[0]*7
        if width:
            bsp=assign if width==4 else 0
            pool=[width,assign,assign,rows-2*assign-bsp,bsp,bsp//64,jobs]
        entered=3*jobs+pool[5]
        counted=k!=a.UNFUSED and p!="default"
        counts=a.panels(len(ids)-prefix,n,guesses,hits) if counted else [0]*3
        mode=p if counted else "stock"
        lines += [f"STATS {guesses} {hits} {jobs} 0",f"AVX2 {entered} {entered} {entered} 0 {rows}",
                  "POOL "+" ".join(map(str,pool)),f"PORTS {mode} "+" ".join(map(str,counts))]
        prev=ids
    return "\n".join(lines+["DETACHED",""])


def fixture(folder):
    state="VSTATE 1 0 1 0 743 743 228 2688"
    (folder/"probe.log").write_text(f"MODEL {a.MODEL} {a.BLOCK}\n{state}\n{b.CHECK}\n{state}\n{state}\n"
        "TOPO 0:0:0 2:1:0 3:1:1 1:0:1\nCLOCK 10 11 11 10 11\nPOOL OK\nDETACHED\n")
    lines=[state,b.CHECK,"NUC "+b.CHECK]
    for v,n,s in b.micro.order(b.micro.LATEST):
        panels,guards=b.micro.SETS[s]
        lines.extend([f"MICRO {v} {n} {s} 12345 {panels} {guards}",
                      f"NUC micro {v} {n} {s} ticks=12345 panels={panels} restores={guards}"])
    (folder/"micro.log").write_text("\n".join(lines+[state,"DETACHED"]))
    topo="TOPO 0:0:0 2:1:0 3:1:1 1:0:1"
    lines=[topo,"CLOCK 50 50 51 51 50"]
    for v,s,g in b.contention.order(False):
        row=f"CONTEND {v} {s} {g} {b.contention.SETS[s]}"+ "".join(
            f" {(0,2,3,1)[i]}:99:100:200" for i in b.contention.GROUPS[g])
        lines.extend([topo,row,"NUC "+row])
    (folder/"smt.log").write_text("\n".join(lines+["DETACHED"]))
    winners={a.BLOCK:"fold",a.GUIDE:"fold"}
    (folder/"selection.json").write_text(json.dumps(winners))
    dev=list(a.frames((a.PREV/"board/A.log").read_text()))
    for stage in ("dev","confirm"):
        qs=b.prompts(stage)
        for t,k,p in b.plan(stage,winners,True):
            data=synthetic(qs[::1 if t==1 else -1],k,p,t,dev if stage=="dev" else None)
            (folder/f"{stage}-{t}-{k}-{p}.log").write_text(data)


class Audits(unittest.TestCase):
    def test_offline(self):
        with TemporaryDirectory() as folder,redirect_stdout(io.StringIO()),redirect_stderr(io.StringIO()):
            root=Path(folder)
            fixture(root)
            dev,hold=b.run(root)
            self.assertEqual((len(dev),len(hold)),(152,112))
            self.assertEqual(len(list(compare.aggregate(hold))),21)
            diagnostic=list(compare.diagnostics(dev,root))
            self.assertEqual(len(diagnostic),18)
            self.assertEqual(len(list(compare.diagnostics(hold,root))),4)
            for result in diagnostic:
                self.assertGreater(result["read_GBs"],0)
                self.assertLess(result["pps_excluding_eos"],result["pps"])
                self.assertEqual(result["hot"],1.0)
                self.assertEqual(result["measured"],1.5 if result["port"]=="fold" else 1.0)
                self.assertEqual(bool(result["double"]),result["kernel"]==a.GUIDE)
                if result["port"]=="stock":
                    self.assertEqual((result["mca"],result["uica"]),(1,1))
            bad=[dict(r,n2=r["n2"]+1) for r in dev]
            with self.assertRaises(AssertionError):
                list(compare.diagnostics(bad,root))
            self.assertEqual(len(list(compare.pairs(dev,False))),40)
            by_task=list(compare.generate([("dev",dev),("confirm",hold)],"tasks",root))
            # Both synthetic selections are fold, so guide comparisons
            # exist for stock and fold, even if real selections differ.
            self.assertEqual(len(by_task),40*4+7*8)
            self.assertEqual(sum(r["stage"]=="confirm" and r["contrast"]=="guide"
                                 for r in by_task),2*8)
            self.assertTrue(all(row["pooled"]==row["round1"]==row["round2"] for row in by_task))
            controls=list(compare.pairs(hold,True))
            self.assertEqual([r["decision"] for r in controls if r["contrast"]=="kernel"],["supported"]*2)
            self.assertEqual([r["pooled"] for r in controls if r["contrast"]=="BSP"],[1.0])
            path=root/"probe.log"
            probe=path.read_text()
            path.write_text(probe.replace("POOL OK","ERROR pool unsupported").replace(
                         "TOPO 0:0:0 2:1:0 3:1:1 1:0:1","ERROR topology"))
            dev,hold=b.run(root)
            self.assertEqual((len(dev),len(hold)),(152,80))
            (root/"smt.log").rename(root/"ignored.log")
            self.assertTrue(all(r["read_GBs"] is None for r in compare.diagnostics(hold,root)))
            (root/"ignored.log").rename(root/"smt.log")
            self.assertFalse(any(r["contrast"]=="BSP" for r in compare.pairs(hold,True)))
            for old,new in [("POOL OK","ERROR pool vector"),("19","17"),("10 11","10 0")]:
                path.write_text(probe.replace(old,new,1))
                with self.assertRaises(AssertionError,msg=old):
                    b.probe(root,False)
            path.write_text(probe)
            session=(root/f"confirm-2-{a.KERNEL['C']}-fold.log").read_text()
            for old,new in [("3f800000","3f800001"),("TOKEN 16 17","TOKEN 16 18"),
                            ("00000000 31","00000000 34"),("PREFIX 0","PREFIX 7"),
                            ("DRAFT 1 80","DRAFT 1 55"),("PORTS fold","PORTS pipe"),
                            ("1ef377ed","00000000"),("DONE eos","DONE limit"),
                            ("STATS 1 1","STATS 0 0"),("POOL 4","POOL 3"),
                            ("predictions_per_s=3","predictions_per_s=2")]:
                self.assertIn(old,session)
                (root/f"confirm-2-{a.KERNEL['C']}-fold.log").write_text(session.replace(old,new,1))
                with self.assertRaises(AssertionError,msg=old):
                    b.model(root,"confirm",False,{a.BLOCK:"fold",a.GUIDE:"fold"},True)
            smt=(root/"smt.log").read_text()
            for old,new in [("2:1:0","2:0:0"),("2:99:100:200 3:99:100:200","2:99:100:200 3:99:201:301")]:
                with self.assertRaises(AssertionError):
                    list(b.contention.table(smt.replace(old,new),False))
            small=(root/"micro.log").read_text()
            for old,new in [("27440","1"),("restores=33","restores=32"),("ticks=12345","ticks=0")]:
                self.assertIn(old,small)
                with self.assertRaises(AssertionError):
                    list(b.micro.table(small.replace(old,new,1),False))

    def test_hot_repeat(self):
        import repeat_hot
        import micro_pairs
        cases=list(repeat_hot.bsp_cases())
        self.assertEqual(len(cases),600)
        self.assertEqual(len(repeat_hot.ap_cases()),200)
        with TemporaryDirectory() as name, redirect_stdout(io.StringIO()), redirect_stderr(io.StringIO()):
            folder=Path(name)
            fixture(folder)
            pairs=list(micro_pairs.rows((folder/"micro.log").read_text()))
            self.assertEqual(len(pairs),108)
            self.assertTrue(all(r["measured"]==1 and r["faster"]==0 for r in pairs))
            state="VSTATE 1 0 1 0 743 743 228 2688"
            topo="TOPO 0:0:0 2:1:0 3:1:1 1:0:1"
            d=folder/"repeat"
            d.mkdir()
            raw=[state,b.CHECK,"NUC "+b.CHECK]
            for v,n,s in cases:
                raw.extend([f"MICRO {v} {n} {s} 2048 2048 33",
                            f"NUC micro {v} {n} {s} ticks=2048 panels=2048 restores=33"])
            bsp="\n".join(raw+[state,"DETACHED"])
            (d/"bsp.log").write_text(bsp)
            raw=[state,topo,"CLOCK 50 51 51 50 50"]
            for v,s,g in repeat_hot.ap_cases():
                msg=f"CONTEND {v} {s} {g} 16384 2:16384:10:17000"
                raw.extend([topo,msg,"NUC "+msg])
            ap="\n".join(raw+[state,"DETACHED"])
            (d/"ap.log").write_text(ap)
            rows={("BSP",n,m):[1.]*20 for m,n,s in cases}
            rows.update({("AP",1,m):[1.]*20 for m in repeat_hot.AP_MODES})
            for tag,gen in (("summary",repeat_hot.stats),("pairs",repeat_hot.contrasts)):
                with (d/(tag+".csv")).open("w") as f:
                    compare.save(gen(rows),f)
            repeat_hot.collect(folder,False)
            for file,text,old,new in [("bsp",bsp," 2048 33"," 2048 32"),("ap",ap,"2:16384:","3:16384:")]:
                path=d/(file+".log")
                path.write_text(text.replace(old,new,1))
                with self.assertRaises(AssertionError):
                    repeat_hot.collect(folder,False)
                path.write_text(text)

    def test_terminal_reconnect(self):
        import verify_board as v
        root = a.HERE/"board"
        text = (a.HERE/"revb/terminal-smoke.log").read_text()
        answer = v.verify_terminal(root, text)
        self.assertEqual((answer["n"],answer["proposed"],answer["hits"]), (38,14,14))
        for old,new in [("POOL OK", "POOL NO"), ("DRAFT 1 80", "DRAFT 1 50"),
                        ("MICROCHECK 80 27440 90", "MICROCHECK 80 27440 89"),
                        ("231 743 228 2688", "231 743 228 832")]:
            with self.subTest(original=old), self.assertRaises(AssertionError):
                v.verify_terminal(root, text.replace(old,new,1))

    def test_cross_experiment_identity(self):
        import verify_board as v
        qs=b.prompts("dev")
        known=list(a.frames((a.PREV/"board/A.log").read_text()))
        k,p=a.KERNEL["C"],"mix"
        raw=synthetic(qs,k,p,1,known)
        first=b.session(raw,k,p,qs,128,1)
        second=list(reversed(first))
        phases=[("earlier","inputs",first),("later","inputs",second)]
        inputs={"inputs":{i:ids for i,_,ids in qs}}
        combined=list(v.combine(phases,inputs))[-1]
        self.assertEqual((combined["answers"],combined["prompts"]),(8,4))
        second[0]=dict(second[0],digest="mismatched")
        with self.assertRaises(AssertionError):
            list(v.combine(phases,inputs))
        with self.assertRaises(AssertionError):
            list(v.combine(phases[:1],dict(inputs,missing={1:[42]})))

    def test_four_worker_comparison(self):
        import four
        with TemporaryDirectory() as name, redirect_stdout(io.StringIO()), redirect_stderr(io.StringIO()):
            root=Path(name)
            folder=root/"four"
            folder.mkdir()
            initial="VSTATE 1 0 1 0 231 743 228 2688"
            (root/"probe.log").write_text((initial+"\n")*3)
            model=f"MODEL {a.MODEL} {a.UNFUSED}"
            for phase in ("start","end"):
                check=[b.CHECK,initial] if phase=="end" else []
                raw=[model,model,initial,"POOL OK",initial,*check,"DETACHED"]
                (folder/(phase+".log")).write_text("\n".join(raw))
            prior=list(a.frames((a.PREV/"board/A.log").read_text()))
            data=[]
            for stage,choice,qs,ref in [("dev",None,b.prompts("dev"),prior),
                                        ("confirm","fold",four.questions(),None)]:
                cases=list(four.schedule(choice))
                n=len(cases)//2
                self.assertEqual([c[1:] for c in cases[:n]],[c[1:] for c in cases[n:][::-1]])
                for t,k,p in cases:
                    text=synthetic(qs[::1 if t==1 else -1],k,p,t,ref)
                    (folder/f"{stage}-{t}-{k}-{p}.log").write_text(text)
                rows=b.series(folder,stage,False,qs,128 if ref else 192,cases,ref)
                with (folder/(stage+".csv")).open("w") as f:
                    b.report(rows,f)
                data.append(rows)
            dev,hold=data
            self.assertEqual(four.select(dev),"fold")
            self.assertEqual([len(x) for x in data],[72,112])
            path=folder/"selection.json"
            path.write_text(json.dumps({four.K4:"fold"}))
            pairs=list(four.pairs(dev,hold,"fold"))
            self.assertEqual(len(pairs),24)
            self.assertEqual(sum(row["decision"]=="supported" for row in pairs),4)
            ratios=list(four.interaction(hold,"fold"))
            self.assertEqual(len(ratios),6)
            self.assertTrue(all(x["interaction"]==1 for x in ratios))
            summary=compare.generate([("dev",dev),("confirm",hold)],"summary",root)
            tasks=list(four.pairs(dev,hold,"fold",taskwise=True))
            self.assertEqual(len(tasks),15*4+9*8)
            for key,table in (("summary",summary),("pairs",pairs),("tasks",tasks),("interaction",ratios),
                              ("quality",b.grades(hold,four.tasks))):
                four.store(folder,key,table,True)
            self.assertEqual(four.run(root),tuple(data))
            path.write_text(json.dumps({four.K4:"mix"}))
            with self.assertRaises(AssertionError):
                four.run(root)
            path.write_text(json.dumps({four.K4:"fold"}))
            file=folder/"end.log"
            file.write_text(file.read_text().replace("POOL OK","ERROR pool vector"))
            with self.assertRaises(AssertionError):
                four.run(root)

    def test_counter_controls(self):
        import controls
        dev=b.prompts("dev")
        past=list(a.frames((a.PREV/"board/A.log").read_text()))
        for port in ("fold","mix"):
            winners={a.BLOCK:port,a.GUIDE:"mix"}
            cases=list(b.plan("control",winners))
            with TemporaryDirectory() as name, redirect_stdout(io.StringIO()):
                folder=Path(name)
                for t,k,p in cases:
                    text=synthetic(dev if t==1 else dev[::-1],k,p,t,past)
                    (folder/f"control-{t}-{k}-{p}.log").write_text(text)
                rows=b.model(folder,"control",False,winners)
                self.assertEqual(len(rows),48 if port=="mix" else 64)
                pairs=list(compare.pairs(rows,False,comparisons=controls.contrasts(winners)))
                self.assertEqual(len(pairs),9 if port=="mix" else 14)
                self.assertTrue(all(r["decision"]=="exploratory" for r in pairs))
                file=folder/f"control-1-{a.GUIDE}-default.log"
                text=file.read_text()
                self.assertIn("PORTS stock 0 0 0",text)
                file.write_text(text.replace("PORTS stock 0 0 0","PORTS stock 10 0 0",1))
                with self.assertRaises(AssertionError):
                    b.model(folder,"control",False,winners)

    def test_guard_state(self):
        narrow="VSTATE 1 0 1 0 1 543 4 832"
        wide="VSTATE 1 0 1 0 743 743 228 2688"
        self.assertEqual(b.context("\n".join([narrow]*2),2),(1,543,4,832))
        self.assertEqual(b.context("\n".join([wide]*3),3),(743,743,228,2688))
        for state in (wide+"\n"+narrow, narrow, narrow.replace("543","6"),wide.replace("228 2688","4 832")):
            with self.assertRaises(AssertionError):
                b.context("\n".join([state,state]) if state!=narrow else state,2)

    def test_old_workload(self):
        with TemporaryDirectory() as folder,redirect_stdout(io.StringIO()),redirect_stderr(io.StringIO()):
            root=Path(folder)
            fixture(root)
            target=root/"history"
            target.mkdir()
            questions=b.prompts("history")
            choices={a.BLOCK:"fold",a.GUIDE:"fold"}
            archived=list(a.frames((a.PREV/"board/A1.log").read_text()))
            for t,k,p in b.plan("history",choices,True):
                stats=None
                if k in a.GUIDE_MODE:
                    stats=[tuple(map(int,l.split()[1:3])) for l in a.events((a.PREV/"board/W1.log").read_text())
                           if l.startswith("STATS ")]
                data=synthetic(questions[::1 if t==1 else -1],k,p,t,archived,stats)
                (target/f"history-{t}-{k}-{p}.log").write_text(data)
            runs=b.history(root)
            self.assertEqual(len(runs),168)
            for pair in compare.pairs(runs,True,history=True):
                self.assertEqual(pair["decision"],"exploratory")
                self.assertEqual(pair["tasks"],12)
            self.assertEqual(len(list(compare.diagnostics(runs,root))),4)
            f=target/f"history-1-{a.GUIDE}-stock.log"
            f.write_text(f.read_text().replace("STATS 10 9","STATS 11 9",1))
            with self.assertRaises(AssertionError):
                b.history(root)

    def test_first_build(self):
        data=a.HERE/"v1"
        self.assertEqual(len(list(b.micro.table((data/"micro.log").read_text()))),64)
        if (data/"vm.log").exists():
            rows=a.vm_log((data/"vm.log").read_text(),True)
            self.assertEqual(sum(r["n"] for r in rows),256)
            raw=(data/"vm.log").read_text()
            for old,new in [("182018048","182018047"),("AVX2 7824","AVX2 7823"),("41a5179a","41a5179b")]:
                self.assertIn(old,raw)
                with self.assertRaises(AssertionError):
                    a.vm_log(raw.replace(old,new,1),True)

    def test_recorded_vm(self):
        # Regenerate tables from the raw records, including the two negative boots.
        for tag in ("v1", "v2", "final", "revb"):
            folder=a.HERE/tag
            for name, processor in (("micro",b.micro),("smt",b.contention)):
                if tag=="v1" and name=="smt":
                    continue
                buf=io.StringIO()
                with redirect_stderr(io.StringIO()):
                    csv.writer(buf,lineterminator="\n").writerows(
                        processor.table((folder/(name+".log")).read_text(),True))
                self.assertEqual(buf.getvalue(),(folder/(name+".csv")).read_text())
        folder=a.HERE/"final"
        trace=(folder/"vm.log").read_text()
        rows=a.vm_log(trace)
        self.assertEqual(len(rows),27)
        self.assertEqual(sum(r["n"] for r in rows),432)
        self.assertEqual(sum(r["entered"] for r in rows),236697)
        buf=io.StringIO()
        a.report(rows,buf)
        self.assertEqual(buf.getvalue(),(folder/"vm.csv").read_text())
        bad=[("STATS 0 0 3256","STATS 0 0 2608"),("AVX2 9768","AVX2 9767"),
             ("PORTS stock 0 0 0","PORTS stock 0 5 0"),("PORT split1","PORT mix"),
             ("49429504 72321024","49429505 72321023"),("ERROR port","ERROR micro")]
        for old,new in bad:
            self.assertIn(old,trace)
            with self.assertRaises(AssertionError,msg=old):
                a.vm_log(trace.replace(old,new,1))

    def test_prefix_vm(self):
        import prefix
        text=(a.HERE/"final/prefix.log").read_text()
        runs=prefix.check(text)
        self.assertEqual([r["reuse"] for r in runs],[0,52,152])
        self.assertEqual(sum(r["n"] for r in runs),98)
        self.assertEqual(sum(r["entered"] for r in runs),131652)
        self.assertEqual(runs[-1]["n4"],0)
        for tag in ("PREFIX 52", "PREFIX 152", "PORTS split1"):
            self.assertIn(tag,text)
            with self.assertRaises(AssertionError):
                prefix.check(text.replace(tag,tag+"9",1))

    def test_pool_vm(self):
        from check_runs import vm_check
        for tag in ("final", "revb"):
            folder=a.HERE/tag
            with redirect_stdout(io.StringIO()) as report:
                vm_check(folder/"pool.log")
            self.assertEqual(report.getvalue(),(folder/"pool.txt").read_text())

    def test_existing_client_and_swap(self):
        from check_vm import check
        data=(a.HERE/"final/compat.log").read_text()
        self.assertIn("NUC MP total=3 enabled=3",data)
        self.assertIn("DRAFT 1 35",data)
        self.assertFalse(any(s.startswith(("PORT ","PORTS ")) for s in data.splitlines()))
        with TemporaryDirectory() as tmp, redirect_stdout(io.StringIO()):
            folder=Path(tmp)
            for name in ("host3.log","dense.jsonl"):
                (folder/name).write_bytes((a.PREV/name).read_bytes())
            (folder/"vm.log").write_text(data)
            check(folder)

    def test_every_matrix_output(self):
        import shadow
        text=(a.HERE/"final/shadow.log").read_text()
        self.assertEqual(shadow.check(text),dict(variants=8,body=61931520,head=2582912,
                         compared=516115456,mismatches=0,restored=5649,predictions=16))
        for counters in ("495452160 20663296 1","495452159 20663296 0","495452160 20663295 0"):
            with self.assertRaises(AssertionError):
                shadow.check(text.replace("495452160 20663296 0",counters))
        with self.assertRaises(AssertionError):
            shadow.check(text.replace("5649 5649 5649","5649 5649 5648"))

    def test_pool_shadow_protocol(self):
        import re
        import shadow
        ref = list(a.frames((a.HERE/f"board/confirm-1-{a.UNFUSED}-plain.log").read_text()))
        query = b.prompts("confirm")[3]
        text = synthetic([query],a.KERNEL["C"],"mix",1,ref,[(0,0)]*3+[(12,9)])
        counts = "PORTS mix 188891136 4406144 0"
        text = re.sub(r"PORTS mix .*",counts,text)
        state = "VSTATE 1 0 1 0 1 543 4 832"
        text = "\n".join(["NUC MP total=4 enabled=4","LOADED "+a.MODEL,state,
                           text.replace("DETACHED","BYE"),state,"NUC PASS"])
        result = shadow.check(text, True)
        self.assertEqual(result["compared"],193297280)
        self.assertEqual(result["jobs"],3761)
        self.assertGreater(result["bsp_rows"],0)
        for x,y in [(counts,counts[:-1]+"1"),("4406144","4406143"),("POOL 4","POOL 3"),
                    ("DRAFT 1 80","DRAFT 1 60"),(state,state.replace("1 543","3 543"))]:
            with self.assertRaises(AssertionError):
                shadow.check(text.replace(x,y,1),True)
        avx=(a.HERE.parents[1]/"nuc/src/panel/avx.rs").read_text()
        code=shadow.patch(avx,True)
        self.assertIn("t.port != Port::Stock && t.port != Port::Mix",code)
        self.assertEqual(code.count("unsafe fn batch<const N:"),1)
        self.assertIn("target.store(bits, Ordering::Relaxed)",code)

    def test_cross_check_models(self):
        first = self.verify_linked(a.HERE/"final")
        second = self.verify_linked(a.HERE/"revb")
        for key, old in first.items():
            if key.startswith("stock"):
                self.assertEqual((int(old["offset"])+16)%64, int(second[key]["offset"]))
            else:
                self.assertEqual(old,second[key])

    def verify_linked(self,folder):
        def table(name):
            with (folder/(name+".csv")).open() as f:
                return {r["name"]:r for r in csv.DictReader(f)}
        mca=table("summary")
        ui=table("uica")
        usage=table("uica_ports")
        work=table("supply")
        linked=table("linked")
        self.assertEqual(len(mca),23)
        for data in (ui,usage,work,linked):
            self.assertEqual(data.keys(),mca.keys())
        for k,d in mca.items():
            data=bytes.fromhex(linked[k]["encoding_hex"])
            self.assertEqual(len(data),int(d["bytes"]))
            self.assertEqual(hashlib.sha256(data).hexdigest(),linked[k]["sha256"])
            self.assertEqual(d["bytes"],linked[k]["bytes"])
            self.assertEqual(d["instructions"],linked[k]["instructions"])
            self.assertEqual(int(d["addr"],16)%64,int(ui[k]["offset"]))
            self.assertEqual(ui[k]["offset"],linked[k]["offset"])
            self.assertEqual(d["uops"],work[k]["mca_uops"])
            self.assertAlmostEqual(sum(float(usage[k]["p"+str(i)]) for i in range(10)),
                                   float(usage[k]["executed"]),delta=0.06)
            if not k.startswith("stock"):
                self.assertEqual((int(d["spills"]),int(d["reloads"])),(0,0))

        return linked

    def test_diagnostic_guest(self):
        import state_vm
        data = a.HERE/"revb"
        self.assertEqual(b.context((data/"statevm.log").read_text(),3),(1,543,4,832))
        trace = (data/"diag.log").read_text()
        self.assertEqual(state_vm.audit(trace),(513,543,4,832))
        for old,new in [("513 543","1 543"),("POOL OK","ERROR pool vector"),
                        (" 2048 33"," 2048 32"), ("MICRO fold","MICRO stock")]:
            self.assertIn(old,trace)
            with self.assertRaises(AssertionError,msg=old):
                state_vm.audit(trace.replace(old,new,1))

    def test_nibble_and_byte_identities(self):
        # Independent integer identities used by the emitted instructions.
        # Exhaustive per operand, not an exhaustive test of a whole model.
        for packed in range(1<<16):
            q0, q1, q2, q3 = [(packed >> shift)&15 for shift in (0,4,8,12)]
            swap = (packed >> 8) | ((packed & 255) << 8)
            self.assertEqual(swap & 15, q2)
            self.assertEqual(packed & 0x0f0f, q0 + 256*q2)
            self.assertEqual((packed >> 4) & 0x0f0f, q1 + 256*q3)
            # Full accumulators at the worst-case input signs for fold.
            self.assertEqual((8 * -32768 * (packed & 0xf0)) >> 4, -262144*q1)
            self.assertEqual((8 * 32767 * (packed & 0xf00)) >> 8, 262136*q2)
            # Each 16-bit lane is biased by 32768 before horizontal addition.
            signed = (packed ^ 32768) - (65536 if packed < 32768 else 0)
            self.assertEqual(signed + 32768, packed)
        for x in range(-32768, 32768):
            lo, hi = x & 255, x >> 8
            for code in range(16):
                self.assertEqual(code*lo + (code*hi << 8) - 8*x, (code-8)*x)
        self.assertLess(8*3840*32768, 1<<31)
        self.assertLess(2*15*255, 1<<15)
        self.assertLess(16*15*255, 1<<16)
        self.assertLess(16*15*128, 1<<15)

    def test_normalized_port_demand(self):
        import pressure
        import replay
        root = a.HERE/"revb"
        rows = list(pressure.normalized(root))
        self.assertEqual(len(rows), 1+2*23)
        replay.verify(root/"demand.csv",replay.matrix,rows)
        with (root/"pressure.csv").open() as f:
            data={r["name"]:r for r in csv.DictReader(f)}
        for name,model,_,*ports in rows[1:]:
            self.assertEqual(len(ports),10)
            if model=="MCA":
                self.assertEqual(ports[6],float(data[name]["p6_pct"]))
                avg=sum(ports[i] for i in (0,1,5))/3
                self.assertAlmostEqual(avg,float(data[name]["p015_avg_pct"]),delta=0.011)
            if not name.startswith("stock"):
                self.assertTrue(all(ports[i]==0 for i in (4,7,8,9)))

    def test_projection(self):
        with redirect_stderr(io.StringIO()):
            buf=io.StringIO()
            csv.writer(buf,lineterminator="\n").writerows(projection.rows(a.HERE/"final"))
        self.assertEqual(buf.getvalue(),(a.HERE/"final/projection.csv").read_text())
        self.assertEqual(projection.loop("split1",1),"split1")
        self.assertEqual(projection.loop("split1",2),"fold2")
        self.assertEqual(projection.loop("split1",4),"shuffle4")

    def test_preregistered_decision(self):
        self.assertEqual(b.judge(1.02,1.05,1.03),"supported")
        self.assertEqual(b.judge(1.02,1.01,1.015),"hold")
        self.assertEqual(b.judge(1.00,1.08,1.04),"hold")
        self.assertEqual(b.judge(1.00,0.98,0.99),"against")

    def test_precision_of_printed_times(self):
        # Same underlying 1.654323501 s. Rounding the time first gives 19.3432.
        self.assertTrue(rate_ok(32, 1.654324, 19.3433))
        self.assertTrue(rate_ok(32, 1.654324, 19.3432))
        for rate in (19.3434, 19.3431, float("nan"), float("inf"), -1):
            self.assertFalse(rate_ok(32, 1.654324, rate))

    def test_count_equations(self):
        self.assertEqual(a.panels(44,16,0,0),[182018048,0,119218176])
        self.assertEqual(a.panels(44,16,6,5),[49429504,72321024,119218176])
        # Nonmultiples and repeated prompts keep their final input.
        for inp in (1,2,3,4,7,15,16,17,34,63,64,122):
            for proposed,hits in ((0,0),(4,3),(6,0)):
                x,y,z=a.panels(inp,16,proposed,hits)
                self.assertEqual(x+2*y+4*z,(inp+15-hits+proposed)*a.BODY+(16-hits+proposed)*a.HEAD)


if __name__=="__main__":
    unittest.main()

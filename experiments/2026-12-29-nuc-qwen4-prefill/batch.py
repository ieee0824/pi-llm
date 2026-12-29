"""Single-client, four-lane QKVZ prompt experiment. Default to local replay."""
import argparse
import json
from collections import defaultdict
from dataclasses import dataclass
from pathlib import Path
import sys

HERE=Path(__file__).resolve().parent
SMP=HERE.parent / "2026-12-29-nuc-qwen4-smp"
sys.path.insert(0,str(SMP))
from analyze import Replay, check_answer, pair, profile, read_stage, replay_one, spread
from bench import originals, match, measure, questions
from compare_reference import reference, render
from paired import HEADER, prefix, orders
from probes import COUNT, client, clock, hello, require
from measure import CASES, ids_for, verify

METHODS=("off","order2","order4","reuse2","reuse4","pair2","pair4")
HELD={
    "fruit": ("桃、りんご、みかんの三つを五十音順に並べてください。果物の名前だけを返してください。", 32),
    "even": ("Write only a Python function is_even(number) that returns True for even integers and False otherwise.", 32),
}
EDGE=(15,16,17,31,32,33)
STAGES=("develop","edge","confirm")


@dataclass(frozen=True)
class Trial:
    case: str
    method: str
    cache: str="off"
    iteration: int=0

    @property
    def detailed(self):
        return self.iteration==0

    def spec(self,mode):
        return self.case,mode,4,self.detailed,self.iteration

    @property
    def key(self):
        return self.case,self.method,self.cache


def schedule(stage, choice):
    require(stage in STAGES,"unknown comparison")
    if stage=="develop":
        require(choice is None,"development has no selected method yet")
        for i, group in enumerate((METHODS,*orders(METHODS))):
            for method in group:
                yield Trial("twice",method,iteration=i)
        return
    require(choice in METHODS[1:],"specific grouped method required")
    methods=("off",choice)
    if stage=="edge":
        for case in ("long", *(f"edge{n}" for n in EDGE)):
            for m in methods:
                yield Trial(case,m)
        return
    # The single checkpoint is tied to both plan and method. Prime with
    # known data *outside* the clock whenever the method changes.
    for j,case in enumerate(HELD):
        seq=methods if j==0 else methods[::-1]
        for cache in ("off","hit"):
            ready=None
            for i, group in enumerate((seq,*orders(seq))):
                for m in group:
                    if cache=="hit" and m!=ready:
                        yield Trial("prime",m,"cold")
                        ready=m
                    yield Trial(case,m,cache,i)


def sizes(method, n, skipped):
    require(method in METHODS and skipped in (0,16) and skipped < n, "group parameters")
    left=n-1-skipped
    if method=="off":
        return 0,0
    fours,tail=divmod(left,4) if method.endswith("4") else (0,left)
    return tail//2, fours


def prior():
    known=originals()
    for phase in ("check","long"):
        rows,_=read_stage(SMP/"results"/phase,phase)
        for r in rows:
            if r["audit"]:
                if r["case"] in known:
                    match(known[r["case"]],r)
                known[r["case"]]=r
    return known


def prompts(stage, known, saved=None):
    out={"twice":(known["twice"]["input"],known["twice"]["limit"])}
    out.update(questions("long",known))
    out["prime"]=(HEADER+[123],1)
    # 248046 is an EOG token. Here it is a prompt token, including after
    # the fixed header. All six cases are compared with reuse disabled.
    ids=HEADER+[219,248046,99,445,87,1,199,4095,22,123,490,10,44,71,81,3,121]
    for n in EDGE:
        out[f"edge{n}"]=(ids[:n],2)
    if stage=="confirm":
        seen={tuple(k["input"]) for k in known.values()}
        seen.update(tuple(x) for x,_ in out.values())
        # Compare to the actual token IDs used in the earlier held-out trials.
        for folder,phase in (("smp","confirm"),("compute","seed-confirm"),("prefix","prefix-confirm")):
            log=HERE.parent/f"2026-12-29-nuc-qwen4-{folder}"/"results"/phase/"runs.jsonl"
            seen.update(tuple(json.loads(x)["input"]) for x in log.read_text().splitlines())
        for k, (text,limit) in HELD.items():
            if saved is None:
                CASES[k]=(text,limit)
                tokens,count=ids_for(k)
            else:
                tokens,count=next(r["input"] for r in saved if r["case"]==k),limit
            require(count==limit and tokens[:16]==HEADER and len(tokens)>18,"template mismatch")
            require(tuple(tokens) not in seen,"duplicate evaluation tokens")
            seen.add(tuple(tokens))
            out[k]=(tokens,limit)
    return out


def collect(q,path,stage,mode,choice,*,replay=False,raw=False,live_inputs=None):
    trials=list(schedule(stage,choice))
    lines=path/"runs.jsonl"
    rows=[json.loads(s) for s in lines.read_text().splitlines()] if replay else []
    require(not replay or len(rows)==len(trials),"wrong request count")
    known=prior()
    inputs=live_inputs if live_inputs is not None else prompts(stage,known,rows if replay and not raw else None)
    before=hello(q,COUNT)
    hz=clock(q)
    q.ask("Q4 SMP","Q4 SMP 2")
    q.ask("Q4 PACKED","Q4 PACKED 2585591808 415")
    saved=None
    clear=True
    first={}
    audited=set()
    for i,trial in enumerate(trials):
        if clear or trial.cache=="cold" or (trial.cache=="off" and saved is not None):
            prefix(q,"CLEAR",False,False,False)
            saved=None
            clear=False
        if trial.cache=="cold":
            prefix(q,"ON",True,False,False)
        if trial.cache=="hit":
            require(saved==trial.method,"checkpoint mismatch")
        if not trial.detailed:
            require(trial.key in audited,"no matching detailed trial")
        case=trial.case
        ids,limit=inputs[case]
        skipped=16 if trial.cache=="hit" else 0
        twos,fours=sizes(trial.method,len(ids),skipped)
        extra=dict(method=trial.method,cache=trial.cache,skipped=skipped,twos=twos,fours=fours)
        fn=path/(case+".f32")
        if replay:
            r=rows[i]
            require((r["case"],r["mode"],r["width"],r["audit"],r["iteration"])==trial.spec(mode)
                    and all(r[k]==v for k,v in extra.items()) and r["input"]==ids
                    and r["limit"]==limit and r["hz"]==hz,"schedule or counts")
            check_answer(r)
            replay_one(q,r,prefill=trial.method)
            if raw and case not in first:
                verify(r,fn.read_bytes())
        else:
            print(f"{i+1}/{len(trials)} {case} {trial.method} {trial.cache} r{trial.iteration}",flush=True)
            r,scores=measure(q,trial.spec(mode),(ids,limit),hz,prefill=trial.method)
            r.update(extra)
            if case in first:
                require(fn.read_bytes()==scores,"first vocabulary")
            else:
                with fn.open("xb") as f:
                    f.write(scores)
            with lines.open("a") as f:
                print(json.dumps(r,separators=(",",":"),allow_nan=False),file=f)
            rows.append(r)
            print("ok",round(r["first_s"],4),round(r["tps"] or 0,4),round(r["total_s"],4),flush=True)
        q.ask("Q4 PREFILL",f"Q4 PREFILL {trial.method} {twos} {fours}")
        if trial.cache=="cold":
            saved=trial.method
        prefix(q,"",trial.cache!="off",saved is not None,bool(skipped))
        if case in known:
            match(r,known[case])
        match(r,first.setdefault(case,r))
        if trial.detailed:
            audited.add(trial.key)
    # Keep the comparison data resident. The client configures the next
    # prompt only after selection, so leave the baseline here.
    prefix(q,"CLEAR",False,False,False)
    cmd=f"Q4 MODE {mode} 4 0"
    q.ask(cmd,cmd)
    q.ask("Q4 PREFILL","Q4 PREFILL off 0 0")
    q.state()
    after=q.memory(COUNT)
    if replay:
        q.end()
    return rows,dict(before=before,after=after,hz=hz,n=len(rows),
                     predictions=sum(len(r["tokens"]) for r in rows),
                     audited_predictions=sum(len(r["tokens"]) for r in rows if r["audit"]),
                     audited_positions=sum(len(r["input"])+len(r["tokens"])-1
                                           for r in rows if r["audit"]))

def supported(pairing):
    first=pairing["first_s"]
    return first["wins"]>=3 and first["improvement_pct"]>=5


def select(comparison):
    eligible=[m for m in METHODS[1:] if supported(comparison["pairs"]["off/"+m])]
    pool=eligible or METHODS[1:]
    first=lambda m: comparison["timing"][m]["first_s"]["median"]
    best=min(map(first,pool))
    # METHODS is in increasing complexity, then number of positions.
    candidate=next(m for m in pool if first(m)<=best*1.01)
    return dict(choice=candidate,supported=bool(eligible),eligible=eligible)


def summarize(rows):
    cases=defaultdict(lambda:defaultdict(list))
    for r in rows:
        if r["iteration"]:
            cases[r["case"]+"/"+r["cache"]][r["method"]].append(r)
    by_case={}
    for label,groups in cases.items():
        scores={}
        comparisons={}
        for m,reps in groups.items():
            require([r["iteration"] for r in reps]==[1,2,3,4],"missing repetitions")
            scores[m]={k:spread([r[k] for r in reps]) for k in
                       ("first_s","tps","predictions_per_s","total_s","calls")}
            scores[m]["jobs"]=spread([r["stats"]["jobs"] for r in reps])
            if not reps[0]["skipped"]:
                scores[m]["q8_ms"]=spread([profile(r)["q8"] for r in reps])
            for n in groups:
                if n!=m and (m=="off" or (m[-1]==n[-1] and METHODS.index(m)<METHODS.index(n))):
                    comparisons[m+"/"+n]=pair(reps,groups[n])
        by_case[label]=dict(timing=scores,pairs=comparisons)
    return by_case


def confirm(by_case,choice):
    decision={}
    for case in HELD:
        key="off/"+choice
        off=by_case[case+"/off"]["pairs"][key]
        hit=by_case[case+"/hit"]["pairs"][key]
        speed=[v["tps"]["improvement_pct"] for v in (off,hit) if "tps" in v]
        decision[case]=dict(unshared=supported(off),cached=hit["first_s"]["improvement_pct"]>=0,
                            continued=all(s>-5.0 for s in speed))
    return decision


def compare(rows,binary,out):
    out.mkdir()
    results={}
    for key in HELD:
        r=next(r for r in rows if r["case"]==key and r["audit"])
        data=reference(r,binary,out)
        match(r,data)
        require(data["logits"]==r["stats"]["logits"],"different Mac scores")
        results[key]=dict(reference=data,text=render(data["tokens"]).decode("utf-8",errors="replace"))
    (out/"result.json").write_text(json.dumps(results,ensure_ascii=False,indent=2)+"\n")
    print("Q4_REFERENCE_OK confirm")


def validate_reference(rows,source,raw):
    checks=json.loads(source.read_text())
    require(set(checks)==set(HELD),"reference coverage")
    for r in rows:
        if r["case"]=="prime":
            continue
        data=checks[r["case"]]
        match(r,data["reference"])
        if r["audit"]:
            require(data["reference"]["logits"]==r["stats"]["logits"],"Mac score digest")
            if raw:
                require(render(r["tokens"]).decode("utf-8",errors="replace")==data["text"],
                        "Mac rendered result")


def replay_stage(path,stage,mode,choice,raw):
    return collect(Replay(path/"wire.log"),path,stage,mode,choice,replay=True,raw=raw)


def main():
    p=argparse.ArgumentParser(description=__doc__,allow_abbrev=False)
    p.add_argument("stage",choices=STAGES)
    p.add_argument("out",type=Path)
    p.add_argument("mode",choices=("pfast","sfast"))
    p.add_argument("--choice",choices=METHODS[1:])
    g=p.add_mutually_exclusive_group()
    g.add_argument("--run",action="store_true")
    g.add_argument("--reference",type=Path)
    g.add_argument("--check-reference",type=Path)
    p.add_argument("--raw",action="store_true")
    a=p.parse_args()
    list(schedule(a.stage,a.choice))
    if a.stage!="develop":
        # Selection depends exclusively on the development log. Edge checks
        # are also replayed before opening a live confirmation session.
        earlier,_=replay_stage(a.out.parent/"develop","develop",a.mode,None,a.raw or a.run)
        choice=select(summarize(earlier)["twice/off"])
        require(a.choice==choice["choice"],"different from development selection")
        if a.stage=="confirm":
            replay_stage(a.out.parent/"edge","edge",a.mode,a.choice,a.raw or a.run)
    if a.run:
        # Tokenization and checking earlier IDs require local files only.
        # Resolve them before creating an output directory or opening the socket.
        live_inputs=prompts(a.stage,prior())
        a.out.mkdir()
        with (a.out/"wire.log").open("x") as log,client(120,log) as q:
            collect(q,a.out,a.stage,a.mode,a.choice,live_inputs=live_inputs)
        print("Q4_PREFILL_OK",a.stage)
        return
    rows,summary=replay_stage(a.out,a.stage,a.mode,a.choice,a.raw)
    if a.reference or a.check_reference:
        require(a.stage=="confirm","reference for confirmation only")
        if a.reference:
            return compare(rows,a.reference,a.out.with_name("ref-confirm"))
        validate_reference(rows,a.check_reference,a.raw)
    summary.update(mode=a.mode,by_case=summarize(rows))
    if a.stage=="develop":
        summary["selection"]=select(summary["by_case"]["twice/off"])
    elif a.stage=="confirm":
        decision=confirm(summary["by_case"],a.choice)
        passed=choice["supported"] and all(all(row.values()) for row in decision.values())
        summary.update(selection=choice,criteria=decision,reference_checked=bool(a.check_reference),
                       adopted=a.choice if a.check_reference and passed else "off")
    print(json.dumps(summary,indent=2,allow_nan=False))


if __name__=="__main__":
    main()

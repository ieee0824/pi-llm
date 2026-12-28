"""Verify top-two bits, outputs, dispatch, state and all three AVX2 panel counts."""
import csv
from pathlib import Path
import sys

HERE=Path(__file__).resolve().parent
BSP=HERE.parent/"2026-12-27-nuc-bsp4"
sys.path.insert(0,str(BSP))
from check_runs import MODEL, KERNEL, PREV, frames, read_answer, counters
from holdout import preflight

UNFUSED="pi-avx2-mp"
BLOCK="pi-block-avx2-mp"
GUIDE=KERNEL["A"]
PORTS=("stock","gpr","direct","pipe","shuffle","fold","split","mix","split1")
BODY=36*((2560+2048+22016)*2048+2048*11008)//256
HEAD=151936*2048//256
assert BODY==10838016 and HEAD==1215488
GUIDE_MODE={k:m for m,k in KERNEL.items()}


def events(text,vm=False):
    for row in text.splitlines():
        line=row.removeprefix("> ")
        if vm and line=="ERROR port":   # intentional negative probes
            continue
        assert not line.startswith(("ERROR","NUC RAM:","質問を処理できません","FAIL")),line
        if line.startswith(("REUSE ","KERNEL ","MODEL ","PORT ","DRAFT ","INPUT ","PREFIX ","TOKEN ",
                            "DONE ","NUC timing ","NUC request ","STATS ","AVX2 ","POOL ","PORTS ",
                            "MICROCHECK ","BYE","DETACHED")):
            yield line


def panels(inputs,n,proposed,hits):
    # All these runs cap the draft at one token, independent of threshold.
    # A proposal computes two positions even when the second is discarded.
    heads=n-hits
    assert 0<=hits<=proposed<heads
    return [(inputs%2+heads-1-proposed)*BODY+(heads-proposed)*HEAD,
            ((inputs//2)%2+proposed)*BODY+proposed*HEAD,
            (inputs//4)*BODY]


def result(it,kernel,port,task,ids,previous,limit):
    mode=GUIDE_MODE.get(kernel,"A")
    r=read_answer(it,mode,task,ids,previous,limit,fused=kernel!=UNFUSED)
    if kernel not in GUIDE_MODE:
        assert r["proposed"]==r["hits"]==0
    want=panels(len(ids)-r["reuse"],r["n"],r["proposed"],r["hits"])
    counted=kernel!=UNFUSED and port!="default"
    key=port if counted else "stock"
    tag=next(it).split()
    assert tag[:2]==["PORTS",key],tag
    counts=counters(iter([" ".join([tag[0],*tag[2:]])]),"PORTS",3)
    assert counts==(want if counted else [0,0,0]),(counts,want)
    return dict(r,kernel=kernel,port=port,n1=counts[0],n2=counts[1],n4=counts[2])


def vm_order(v1):
    if not v1:
        yield UNFUSED,"plain"
    names=PORTS[:6] if v1 else PORTS
    for port in names:
        yield BLOCK,port
    for port in names[::-1]:
        yield GUIDE,port
    for mode,port in [("B","stock"),("C","stock"),("C","fold" if v1 else "mix"),("B","fold" if v1 else "mix")]:
        yield KERNEL[mode],port
    if not v1:
        for mode in ("B","C"):
            yield KERNEL[mode],"split"
        for mode in ("C","B"):
            yield KERNEL[mode],"split1"


def vm_log(text,v1=False):
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    assert text.count("NUC MP total=4 enabled=4")==1
    assert "NUC PASS" in text and "--- PASS: TestNucPort3BVM" in text
    assert text.count("LOADED "+MODEL)==1
    assert text.splitlines().count("ERROR port")==(1 if v1 else 2)
    reference=list(frames((PREV/"host3.log").read_text()))[1]
    order=list(vm_order(v1))
    assert list(frames(text))==[reference]*len(order)
    ids=list(map(int,reference[0].split()[1:]))
    assert len(ids)==44
    it=iter(events(text,True))
    assert next(it)=="REUSE 1" and next(it)=="POOL OK"
    assert next(it)==("MICROCHECK 56 19208 63" if v1 else "MICROCHECK 80 27440 90")
    results=[]
    for kernel,port in order:
        assert next(it)=="KERNEL "+kernel
        assert next(it)==f"MODEL {MODEL} {kernel}"
        if kernel!=UNFUSED:
            assert next(it)=="PORT "+port
        if kernel in GUIDE_MODE:
            assert next(it)=="DRAFT 1 80"
        r=result(it,kernel,port,1,ids,[],32)
        assert (r["n"],r["eos"])==(16,True)
        assert (r["proposed"],r["hits"])==((6,5) if kernel in GUIDE_MODE else (0,0))
        results.append(r)
    assert next(it)=="BYE" and not list(it)
    assert len({r["digest"] for r in results})==1
    return results


def report(rows,out):
    cols=["kernel","port","trial","task","inputs","reuse","n","first","decode","total","pps","proposed","hits",
          "jobs","rows","entered","n1","n2","n4","slices","overlap","digest"]
    w=csv.DictWriter(out,fieldnames=cols,extrasaction="ignore",lineterminator="\n")
    w.writeheader()
    for r in rows:
        w.writerow(dict(r,pps=round((r["n"]-1)/r["decode"],6)))


if __name__=="__main__":
    report(vm_log(Path(sys.argv[1]).read_text(),"--v1" in sys.argv),sys.stdout)

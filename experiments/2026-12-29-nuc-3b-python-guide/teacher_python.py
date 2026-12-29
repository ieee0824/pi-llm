"""Build teacher-only features on the Mac. Never execute generated responses."""
from hashlib import file_digest, sha256
import json
from pathlib import Path
import struct
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
from prompts import make
sys.path.insert(0,str(HERE.parent / "2026-12-29-nuc-3b-draft-retrieval"))
import dataset

QHASH = "1ac33a9231428822fcf5682d880e01ce3145fb5dfd28cdedc123b451e86acf09"
IHASH = "09336cc8f0c79f6b6046ce6aff16ddead4ece483c1b0e4f773aa1dfbb83caffc"
MHASH = "b8d9a64357de5a2f39d398cad24d84077a937b0061f1f963c0cc0bde12af07b7"
MODEL = Path("build/nuc/qwen-3b/boot/model.sfm")


def checked(stage):
    text=(stage/"questions.json").read_bytes()
    ids=(stage/"inputs.json").read_bytes()
    assert sha256(text).hexdigest()==QHASH and sha256(ids).hexdigest()==IHASH
    names, questions = zip(*make())
    assert list(questions)==json.loads(text)
    seed,*prompts = json.loads(ids)
    assert len(set(names))==len(set(map(tuple,prompts)))==len(prompts)==512
    known=dataset.training()
    for suite in ("coding","policy"):
        known.update(tuple(p) for p in dataset.data(suite)[0].values())
    assert len(known)==338 and not known.intersection(map(tuple,prompts))
    historical = list(json.loads(Path("build/nuc/coder3b/train/questions.json").read_text()))
    historical += [s for _,s,_ in dataset.old.cross.prompts("coding")[0]]
    historical += [s for _,s,_ in dataset.old.c.m.question_set("policy")[0]]
    assert not any(name+"(" in q for name in names for q in historical)
    print("inputs",len(prompts),min(map(len,prompts)),max(map(len,prompts)),IHASH)
    print("training names distinct, disjoint from old teacher and both development suites")
    return seed,prompts


def collect(stage, dst):
    seed, prompts=checked(stage)
    assert dst.name=="python-guide-20261229" and not dst.exists()
    with MODEL.open("rb") as f:
        assert file_digest(f,"sha256").hexdigest()==MHASH
    sys.path.insert(0,str(HERE.parent/"2026-12-28-nuc-3b-multistep"))
    import make_examples as producer
    old,mx=producer.old,producer.mx
    old.D,old.FF,old.LAYERS,old.SIZE,old.CRC=old.PROFILES["3b"]
    mx.set_cache_limit(128<<20)
    model=old.weights(MODEL)
    (probe,_),=producer.generate(model,[seed],limit=2)
    assert probe==[17,151645]
    print("sanity",probe,"MLX",mx.__version__,"model",MHASH)
    dst.mkdir()
    start=time.monotonic()
    order=sorted(range(len(prompts)),key=lambda i:len(prompts[i]))
    rows=0
    results=[None]*len(prompts)
    tmp=dst/"records.tmp"
    with tmp.open("xb") as out:
        for offset in range(0,len(order),32):
            idx=order[offset:offset+32]
            batch=[prompts[i] for i in idx]
            for i,(tokens,record) in zip(idx,producer.generate(model,batch,limit=112),strict=True):
                n=len(tokens)-1
                assert len(record)==16392*n and n>=0
                out.write(struct.pack("<III",i,n,tokens[0]))
                out.write(record)
                results[i]=tokens
                rows+=n
            print(f"done={offset+len(batch)} rows={rows} peak_MiB={mx.get_peak_memory()//(1<<20)} "
                  f"elapsed={time.monotonic()-start:.2f}s",flush=True)
        assert out.tell()==len(order)*12+rows*16392
    raw=(json.dumps(results,separators=(",",":"))+"\n").encode()
    print("ids_sha256="+sha256(raw).hexdigest())
    with tmp.open("rb") as f:
        print("teacher_sha256="+file_digest(f,"sha256").hexdigest())
    (dst/"ids.json").write_bytes(raw)
    tmp.rename(dst/"records.bin")


if __name__=="__main__":
    if not __debug__:
        raise ValueError("requires assertions")
    if len(sys.argv)==2:
        checked(Path(sys.argv[1]))
    else:
        collect(Path(sys.argv[1]),Path(sys.argv[2]))

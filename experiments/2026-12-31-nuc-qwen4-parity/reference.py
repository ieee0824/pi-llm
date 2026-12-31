"""Hold out a long code completion. Uses the unpatched pinned reference."""
from pathlib import Path
import sys, subprocess, hashlib, json
sys.path.insert(0,str(Path(__file__).resolve().parent.parent/"2026-12-29-nuc-qwen-moe"))
from measure import REFERENCE, CACHE, name, vocab

def prepare(out):
    code="".join(f"def inc_{i}(n): return n + {i}\n" for i in range(90))
    def encode(n):
        return list(map(int,vocab("encode",(code+"# padding"+" pad"*n+
            "\nWrite just the next Python function inc_90, without markdown.").encode()).split()))
    ids=encode(2112-len(encode(0)))
    assert len(ids)==2112
    out.mkdir()
    (out/"ids").write_text(" ".join(map(str,ids))+"\n")
    with (out/"ids").open() as src,(out/"tokens").open("x") as dst,(out/"log").open("x") as log:
        subprocess.run([REFERENCE,CACHE/name(1),"run-all","4",out/"all.f32"],
                       stdin=src,stdout=dst,stderr=log,check=True)
    data=(out/"all.f32").read_bytes()
    assert len(data)==len((out/"tokens").read_text().splitlines())*248320*4
    print(hashlib.sha256(data).hexdigest())

if __name__=="__main__":
    prepare(Path(sys.argv[1]))

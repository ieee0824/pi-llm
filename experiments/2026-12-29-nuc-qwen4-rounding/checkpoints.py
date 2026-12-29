"""Count aligned, same-size diagnostic tensors. Keep compact per-stage digests."""
import csv
from hashlib import sha256
import json
from pathlib import Path
import sys

sys.path.insert(0,str(Path(__file__).resolve().parent))
from drift import groups


def count(ref, candidate, name, writer):
    rows={}
    for a,b in zip(groups(ref),groups(candidate),strict=True):
        pos,src=a
        local_pos,dst=b
        if pos!=local_pos:
            raise ValueError("position alignment")
        for k,v in dst.items():
            if k not in src or len(src[k])!=len(v):
                continue
            stage=k[2]
            r=rows.setdefault(stage,[0,0,0,0,sha256(),sha256()])
            r[0]+=1
            r[1]+=len(v)
            p,q=src[k].tobytes(),v.tobytes()
            if p!=q:
                r[2]+=sum(i!=j for i,j in zip(src[k],v,strict=True))
                r[3]+=sum(i!=j for i,j in zip(src[k].cast('B').cast('I'),
                                             v.cast('B').cast('I'),strict=True))
            header=json.dumps([*k,len(v)],separators=(',',':')).encode()+b'\n'
            for h,raw in ((r[4],p),(r[5],q)):
                h.update(header)
                h.update(raw)
    if not rows:
        raise ValueError("empty comparison")
    for tag,(n,values,num,bits,left,right) in sorted(rows.items()):
        writer.writerow([name,tag,n,values,num,bits,left.hexdigest(),right.hexdigest()])


if __name__=="__main__":
    base=Path(sys.argv[1])
    w=csv.writer(sys.stdout,lineterminator='\n')
    w.writerow("input,stage,tensors,values,unequal,bit_mismatches,ref_sha256,host_sha256".split(','))
    count(base/'ref-n1/trace.bin',base/'rust-I-n1/trace.bin','next',w)
    count(base/'ref-trace-m/trace.bin',base/'rust-I-m1/trace.bin','math',w)

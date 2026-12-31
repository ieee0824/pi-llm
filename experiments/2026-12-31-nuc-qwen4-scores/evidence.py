"""Recheck all stage boundaries against the saved CPU, guest and host runs."""
import json
from pathlib import Path
import struct
import sys
sys.path.insert(0,str(Path(__file__).resolve().parent))
from compare import report
from layers import differences
from replay import replay

def split_scores(path):
    pairs = {}
    layer = None
    for line in path.read_text().splitlines():
        if line.startswith("REPLAY "):
            layer=line.split()[1]
        if line.startswith("PAIR "):
            _,i,a,b,mask=line.split()
            if float.fromhex(mask)==0:
                pairs[int(i)] = (float.fromhex(a),float.fromhex(b))
    assert layer=="indexer_score-11" and len(pairs)==2947//4
    def order(j):
        return sorted(pairs,key=lambda i:(-pairs[i][j],i))
    separate,fused = order(0),order(1)
    delta=sorted(set(separate[:512]) ^ set(fused[:512]))
    def bits(x):
        return struct.pack(">f",x).hex()
    return dict(visible=len(pairs), scores_changed=sum(x!=y for x,y in pairs.values()),
                boundary=[dict(group=i,split_rank=separate.index(i)+1,fma_rank=fused.index(i)+1,
                               split=bits(pairs[i][0]),fma=bits(pairs[i][1])) for i in delta])

def routes(path):
    events=[]
    for line in path.read_text().splitlines():
        if not line.startswith("TIE "):
            continue
        _,call,name,b,e,value,*ids=line.split()
        ids=list(map(int,ids))
        # 39 non-empty argsorts per unprojected token, 40 on the last.
        pos,layer=divmod(int(call)-1,39)
        if (pos,layer)==(4096,0):
            pos,layer=4095,39
        assert int(name.split("-")[-1])==layer and len(ids)==int(e)-int(b)
        if ids!=sorted(ids):
            events.append(dict(pos=pos,layer=layer,start=int(b),original=ids))
    return events

def collect(d):
    out=report(d)
    for stage in ("tie","angle","route","split"):
        layer=differences(d/(stage+".log"),d/"host.log")
        for name,count in (("l_last",4096*39+1),("indexer_k_raw",40960),
                           ("indexer_pool_k_new",10240),("indexer_q",20450)):
            assert layer[name]["count"]==count and layer[name]["missing"]==0
        out[stage]["layers"]=layer
        if stage in ("route","split"):
            out[stage]["moe_changes"]=routes(d/(stage+".stderr"))
    out["arithmetic"]=split_scores(d/"split.stderr")
    out["pairs"]=[replay(d,p,l) for p,l in [(789,36),(1482,2)]]
    return out

if __name__=="__main__":
    print(json.dumps(collect(Path(sys.argv[1])),indent=2))

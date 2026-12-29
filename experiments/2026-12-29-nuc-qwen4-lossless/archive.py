"""Host-only, lossless Qwen4-35B-A3B Q4_K_M storage. Does not control the NUC."""
import argparse
from collections import Counter, defaultdict
import contextlib
import ctypes as c
import dataclasses
from hashlib import sha256
import json
import os
from pathlib import Path
import re
import shutil
import statistics
import struct
import sys
import time

HERE=Path(__file__).resolve().parent
BUILD=HERE.parents[1]/"build"/"nuc"/"qwen-moe"/"lossless"
sys.path.insert(0,str(HERE.parent/"2026-12-29-nuc-qwen-moe"))
from layout import load,require,FILES,REVISION,name
from fetch import CACHE

MAGIC=b"PILLM-Q4LOSS-1\0"+bytes.fromhex(REVISION)
DESC=struct.Struct("<BBBII")
OVERHEAD=DESC.size+32
MAX=5<<20
ENCODED=2*MAX+(1<<20)
KINDS=["gap","F32","BF16","Q8_0","IQ4_NL","Q4_K"]
BLOCK=[1,4,2,34,18,144]
MODES="UZSRCD"
OPTIONS=["UZ","UZS","UZS","UZSR","UZSR","UZSRCD"]
TOTAL=sum(n for n,_ in FILES)

class Codec:
    def __init__(self):
        self.lib=c.CDLL(str(BUILD/"codec.so"))
        for fun in (self.lib.qpack,self.lib.qunpack):
            fun.argtypes=(c.c_uint,c.c_uint,c.c_char_p,c.c_size_t,c.c_void_p,c.c_size_t)
            fun.restype=c.c_size_t
        self.output=c.create_string_buffer(ENCODED)

    def compress(self,kind,mode,data):
        require(0<len(data)<=MAX and mode in OPTIONS[kind],"encoding parameters")
        n=self.lib.qpack(kind,MODES.index(mode),data,len(data),self.output,ENCODED)
        require(0<n<=ENCODED,"encoder rejected frame")
        return self.output[:n]

    def decompress(self,kind,mode,data,want):
        require(0<want<=MAX and 0<len(data)<=ENCODED and mode in OPTIONS[kind],
                "decoding parameters")
        n=self.lib.qunpack(kind,MODES.index(mode),data,len(data),self.output,want)
        require(n==want,"decoder rejected frame")
        return self.output[:want]

@dataclasses.dataclass(frozen=True)
class Frame:
    part: int
    offset: int
    length: int
    kind: int
    tensor: str
    number: int

def frames(folder):
    _,tensors=load(folder)
    for part,(length,_) in enumerate(FILES,1):
        regions=sorted((t.start,t.size,KINDS.index(t.kind),k)
                       for k,t in tensors.items() if t.part==part)
        end=0
        for start,size,kind,k in regions+[(length,0,0,"")]:
            require(end<=start<=start+size<=length,"layout")
            for base,total,typ,label in ((end,start-end,0,""),(start,size,kind,k)):
                step=4718592//BLOCK[typ]*BLOCK[typ]
                require(total%BLOCK[typ]==0,"partial weight block")
                for i,off in enumerate(range(0,total,step)):
                    yield Frame(part,base+off,min(step,total-off),typ,label,i)
            end=start+size

def samples(folder):
    full=list(frames(folder))
    require(sum(f.length for f in full)==TOTAL,"file lengths")
    samples=[[],[]]
    for f in full:
        if f.kind!=5:continue
        m=re.fullmatch(r"blk\.(\d+)\.ffn_(gate|up|down)_exps\.weight",f.tensor)
        require(m and f.length==4718592,"expert shape")
        l=int(m[1])
        if l in [0,12,24,36] and f.number==0: samples[0].append(f)
        if l in [3,15,27,39] and f.number==31: samples[1].append(f)
    for k in range(1,5):
        order=sorted((f for f in full if f.kind==k),key=lambda f:-f.length)
        for s in (0,1):
            samples[s].extend(order[s:8:2])
    for split in samples:
        require(Counter(f.kind for f in split)=={1:4,2:4,3:4,4:4,5:12},"sample counts")
    both=sorted(samples[0]+samples[1],key=lambda f:(f.part,f.offset))
    require(all(a.part!=b.part or a.offset+a.length<=b.offset for a,b in zip(both,both[1:])),
            "overlapping samples")
    return samples

def read_exact(f,n):
    data=f.read(n)
    require(len(data)==n,"truncated stream")
    return data

def bench(folder,split):
    codec=Codec()
    selected=samples(folder)[split]
    rows=[]
    sums=defaultdict(list)
    for f in sorted(selected,key=lambda v:(v.part,v.offset)):
        with (folder/name(f.part)).open("rb") as src:
            src.seek(f.offset)
            raw=read_exact(src,f.length)
        for mode in OPTIONS[f.kind]:
            t=time.monotonic()
            enc=codec.compress(f.kind,mode,raw)
            t2=time.monotonic()
            restored=codec.decompress(f.kind,mode,enc,len(raw))
            t3=time.monotonic()
            require(restored==raw,"byte mismatch")
            size=len(enc)+OVERHEAD
            rows.append(dict(**dataclasses.asdict(f),mode=mode,bytes=size,enc_s=t2-t,dec_s=t3-t2))
            sums[f.kind,mode].append((size,len(raw)))
    summary={}
    for (k,m),pairs in sums.items():
        size=sum(a for a,_ in pairs)
        base=sum(b for _,b in pairs)
        rates=[1-a/b for a,b in pairs]
        summary.setdefault(KINDS[k],{})[m]=dict(frames=len(pairs),size=size,base=base,
                     saved=1-size/base,low=min(rates),median=statistics.median(rates),high=max(rates))
    choice={"gap":"Z"}
    for k,modes in summary.items():
        choice[k]=min(modes,key=lambda m:modes[m]["size"])
    return dict(split=("development","confirmation")[split],summary=summary,best=choice,frames=rows)

# Fixed on the development split. Each frame may fall back to raw bytes.
CHOICE="ZSSRRD"
MAX_FRAMES=16384

def descriptor(part,kind,mode,n,encoded):
    require(1<=part<=len(FILES) and 0<=kind<len(KINDS),"frame identifiers")
    require(mode in OPTIONS[kind] and 0<n<=MAX and n%BLOCK[kind]==0,"frame layout")
    require(0<encoded<=n and (mode!="U" or n==encoded),"frame length")
    return DESC.pack(part,kind,MODES.index(mode),n,encoded)

def store_frame(output,codec,f,raw):
    m=CHOICE[f.kind]
    encoded=codec.compress(f.kind,m,raw)
    if len(encoded)>=len(raw):
        m,encoded='U',raw
    h=descriptor(f.part,f.kind,m,f.length,len(encoded))
    digest=sha256(h)
    digest.update(encoded)
    output.write(h)
    output.write(digest.digest())
    output.write(encoded)
    return m,len(encoded)+OVERHEAD

def read_frame(fp,codec,part,left):
    h=read_exact(fp,DESC.size)
    file_id,kind,i,n,length=DESC.unpack(h)
    require(part==file_id and n<=left and i<len(MODES),"file or frame range")
    mode=MODES[i]
    descriptor(file_id,kind,mode,n,length)
    want=read_exact(fp,32)
    data=read_exact(fp,length)
    digest=sha256(h)
    digest.update(data)
    require(digest.digest()==want,"frame hash mismatch")
    return kind,mode,codec.decompress(kind,mode,data,n)

class Stats:
    def __init__(self,label):
        self.label=label
        self.t0=time.monotonic()
        self.totals=defaultdict(Counter)
        self.count=0
        self.n=0
        self.size=len(MAGIC)

    def update(self,k,m,n,size):
        counter=self.totals[KINDS[k]]
        counter.update({"bytes":n,"stored":size,"frames":1,"raw":int(m=="U")})
        self.n+=n
        self.size+=size
        self.count+=1
        require(self.count<=MAX_FRAMES,"too many frames")
        if self.count%250==0 or self.count==1 or self.n==TOTAL:
            print(self.label,self.count,self.n,"of",TOTAL,"stored",self.size,
                  "seconds",round(time.monotonic()-self.t0,2),flush=True)

    def report(self):
        require(self.n==TOTAL,"wrong uncompressed length")
        return dict(operation=self.label,files=len(FILES),frames=self.count,original=self.n,
                    bytes=self.size,rate=1-self.size/self.n,by_kind=dict(self.totals),
                    seconds=time.monotonic()-self.t0)

def verify(path,extract=None):
    """Verify against the three published hashes, even without the original files."""
    codec=Codec()
    stats=Stats('extract' if extract else 'verify')
    require(path.is_file() and not path.is_symlink(),"need an archive file")
    if extract:
        require(not extract.exists() and not extract.is_symlink(),"use a new output directory")
        require(shutil.disk_usage(extract.parent).free>TOTAL+(2<<30),"restore capacity")
        extract.mkdir(mode=0o700)
    with path.open("rb") as source:
        require(read_exact(source,len(MAGIC))==MAGIC,"wrong version or revision")
        for part,(size,pin) in enumerate(FILES,1):
            digest=sha256()
            left=size
            if extract:
                tmp=extract/(name(part)+".partial")
            with (tmp.open("xb") if extract else contextlib.nullcontext()) as dst:
                while left:
                    off=source.tell()
                    kind,m,raw=read_frame(source,codec,part,left)
                    digest.update(raw)
                    if dst: dst.write(raw)
                    left-=len(raw)
                    stats.update(kind,m,len(raw),source.tell()-off)
                require(digest.hexdigest()==pin,"original file hash mismatch")
                if dst:
                    dst.flush()
                    os.fsync(dst.fileno())
            print("restored SHA256",part,pin,flush=True)
        require(source.read(1)==b"" and source.tell()==stats.size,"archive trailing data")
    if extract:
        for part in range(1,len(FILES)+1):
            tmp=extract/(name(part)+".partial")
            os.link(tmp,extract/name(part))
            tmp.unlink()
    return stats.report()

def pack(folder,path):
    require(not path.exists() and not path.is_symlink(),"archive exists")
    temp=path.with_name(path.name+".partial")
    require(not temp.exists() and not temp.is_symlink(),"partial archive exists")
    require(folder.is_dir() and not folder.is_symlink(),"need GGUF folder")
    full=list(frames(folder))
    require(1<=len(full)<=MAX_FRAMES and sum(f.length for f in full)==TOTAL,"frame plan")
    path.parent.mkdir(exist_ok=True)
    require(not path.parent.is_symlink(),"symlink destination")
    require(shutil.disk_usage(path.parent).free>TOTAL+(2<<30),"archive capacity")
    codec=Codec()
    stats=Stats("pack")
    with temp.open("xb") as out:
        out.write(MAGIC)
        for part,(size,pin) in enumerate(FILES,1):
            original=folder/name(part)
            require(original.is_file() and not original.is_symlink() and original.stat().st_size==size,
                    "original size or file type")
            digest=sha256()
            with original.open("rb") as src:
                for f in full:
                    if f.part!=part: continue
                    require(src.tell()==f.offset,"non-contiguous plan")
                    raw=read_exact(src,f.length)
                    digest.update(raw)
                    m,written=store_frame(out,codec,f,raw)
                    stats.update(f.kind,m,f.length,written)
                require(src.tell()==size and not src.read(1) and digest.hexdigest()==pin,
                        "source changed or wrong GGUF")
            print("original SHA256",part,pin,flush=True)
        out.flush()
        os.fsync(out.fileno())
        require(out.tell()==stats.size,"archive length mismatch")
    result=stats.report()
    print(json.dumps(result,sort_keys=True),flush=True)
    check=verify(temp)
    require(all(result[k]==check[k] for k in ("original","bytes","by_kind","frames")),
            "archive accounting discrepancy")
    os.link(temp,path)
    temp.unlink()
    return check

def main():
    p=argparse.ArgumentParser(description=__doc__)
    sub=p.add_subparsers(dest="action",required=True)
    b=sub.add_parser("bench")
    b.add_argument("split",choices=("development","confirmation"))
    b.add_argument("--folder",type=Path,default=CACHE)
    for action in ("verify","pack","extract"):
        a=sub.add_parser(action)
        a.add_argument("archive",type=Path)
        if action=="pack":a.add_argument("--folder",type=Path,default=CACHE)
        if action=="extract":a.add_argument("destination",type=Path)
    args=p.parse_args()
    if args.action=="bench":
        print(json.dumps(bench(args.folder,int(args.split=="confirmation")),indent=2))
        return
    if args.action=="pack":
        result=pack(args.folder,args.archive)
    else:
        result=verify(args.archive,getattr(args,"destination",None))
    print(json.dumps(result,sort_keys=True),flush=True)

if __name__=="__main__":
    main()

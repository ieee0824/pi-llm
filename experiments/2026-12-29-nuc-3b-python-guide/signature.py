"""Development replay of bounded, prompt-only Python declaration copying."""
import itertools
from pathlib import Path
import re
import struct
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
import score as sc

DEF=(750,707)
END=982
NAME=rb"[a-zA-Z_][a-zA-Z_0-9]*"
DECL=re.compile(b" "+NAME+rb"\("+NAME+rb"(?:, ?"+NAME+rb")*\)")
MAX=40

def tokenizer(root):
    vocab=(root/"vocab.bin").read_bytes()
    offsets=[i[0] for i in struct.iter_unpack("<I",(root/"offsets.bin").read_bytes())]
    assert len(offsets)==151666 and offsets[-1]==len(vocab)
    def piece(i):
        return vocab[offsets[i]:offsets[i+1]]
    assert [piece(i) for i in (*DEF,END)]==[b"def",b" def",b"):\n"]
    return piece


def extract(prompt,piece,close):
    templates=set()
    for i,t in enumerate(prompt):
        if not piece(t).startswith(b" "):
            continue
        buf=b""
        for j in range(i,min(i+MAX,len(prompt))):
            x=piece(prompt[j])
            if prompt[j]>=151643 or not x or len(buf)+len(x)>160:
                break
            buf+=x
            if b")" not in x:
                continue
            if x in (b")",b").",b"):",b"),") and DECL.fullmatch(buf.rstrip(b".:,")):
                templates.add(tuple(prompt[i:j])+((END,) if close else ()))
            break
    return templates.pop() if len(templates)==1 else ()


def fill(template,known,draft,cap,bridge):
    if not template or cap==0:
        return draft
    aligned=known[-len(template):]
    for j,v in enumerate(reversed(aligned)):
        if v in DEF:
            if tuple(aligned[len(aligned)-j:]) == template[:j]:
                return template[j:j+cap]
            break
    if bridge:
        for j,t in enumerate(draft):
            if t in DEF:
                return (draft[:j+1]+template)[:cap]
    return draft


def extend(suite,original,piece,close,bridge):
    inputs,seqs,_,_=sc.traces(suite)
    updates={}
    for q,seq in seqs.items():
        template=extract(inputs[q],piece,close)
        known=[]
        for i,x in enumerate(seq[:-1]):
            known.append(x.token)
            d,calls,cap=original[q,i]
            updates[q,i]=(fill(template,known,d,cap,bridge),calls,cap)
    return updates


def test(piece):
    # Standalone names are arbitrary. Tests exercise untrusted token boundaries.
    vals=[b" demo",b"_3",b"(a",b",",b" b",b").",b" other",b"hello"]
    ids=[0,1,2,3,4,5]
    t=extract(ids,vals.__getitem__,True)
    assert t==(0,1,2,3,4,END)
    assert not extract(ids+[6]+ids[1:],vals.__getitem__,True)
    assert extract(ids+ids,vals.__getitem__,True)==t
    assert not extract(ids[:-1],vals.__getitem__,True)
    assert fill(t,[750],(),3,False)==(0,1,2)
    assert fill(t,[750,0,1],(11,),1,False)==(2,)
    assert fill(t,[750,0,1,2,3,4],(11,),2,False)==(END,)
    assert fill(t,[750,6],(11,),1,True)==(11,)
    assert fill(t,[17],(198,750),3,True)==(198,750,0)
    assert fill(t,[17],(198,750),3,False)==(198,750)
    assert fill((),[750],(1,2),2,True)==(1,2)


def main():
    piece=tokenizer(Path("build/qwen/assets"))
    test(piece)
    rows=[]
    per=[]
    for suite in sc.replay.SUITES:
        for mode,cut in (("old",40),("mix",40),("mix",30)):
            orig=sc.compute(suite,mode,cut)
            ref=sc.replay.walk(suite,variants=orig)
            for close,bridge in itertools.product((False,True),repeat=2):
                opts=extend(suite,orig,piece,close,bridge)
                scores=sc.replay.walk(suite,variants=opts)
                label=f"{mode}-{cut}-{int(close)}{int(bridge)}"
                info=sc.replay.row(label,suite,scores,ref,0.)
                info["saved_old"]=sc.replay.row(label,suite,scores,sc.reference(suite),0.)["saved"]
                rows.append(info)
                for q,r in scores.items():
                    per.append(dict(label=label,suite=suite,q=q,**r,base_ms=ref[q]["ms"]))
                print(suite,label,info["passes"],info["wins"],info["saved"],info["saved_old"])
    sc.replay.write(HERE/"signature.csv",rows)
    sc.replay.write(HERE/"signature-questions.csv",per)


if __name__=="__main__":
    if not __debug__:
        raise ValueError("requires assertions")
    main()

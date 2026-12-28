"""Look up the exact EVEX forms of the linked 32-element gate loop on TGL."""
from collections import Counter
import csv
import hashlib
from pathlib import Path
import re
import sys
from xml.etree import ElementTree as ET


def form(row):
    mnemonic, args = row.upper().split(None, 1)
    if mnemonic == "VCMPLT_OQPS":
        return "VCMPPS (K, ZMM, ZMM, I8)"
    args=args.replace(" {K1}", ", K")
    args=re.sub(r"ZMMWORD PTR \[[^]]+\]", "M512",args)
    args=re.sub(r"ZMM\d+","ZMM",args)
    args=re.sub(r"0X[0-9A-F]+","I8",args)
    return f"{mnemonic} ({args})"


def lookup(path, counts):
    with path.open("rb") as src:
        digest=hashlib.file_digest(src,"sha256").hexdigest()
    assert digest=="e5e702caaf04c4fc1f75192a9bbe4d8554b3e174f7933a14d124cc33ca677ab3"
    result={}
    for _,node in ET.iterparse(path):
        if node.tag!="instruction":
            continue
        key=node.get("string")
        if key in counts:
            assert node.get("evex")=="1" and key not in result
            m=node.find("architecture[@name='TGL']/measurement")
            assert m is not None
            # Use indexed addressing results when a separate measurement exists.
            suffix="_indexed" if "M512" in key and "ports_indexed" in m.attrib else ""
            latencies=set()
            for lat in m.findall("latency"):
                for field,label in [("cycles",""), ("cycles_addr","addr"), ("cycles_mem","mem")]:
                    if lat.get(field):
                        bound="<=" if lat.get(field+"_is_upper_bound")=="1" else ""
                        latencies.add(label+bound+lat.get(field))
            result[key]=dict(form=key,count=counts[key],indexed_sample=int(bool(suffix)),
                uops=int(m.get("uops"+suffix)),ports=m.get("ports"+suffix),
                latency="/".join(sorted(latencies)),loop_cpi=m.get("TP_loop"+suffix),
                unrolled_cpi=m.get("TP_unrolled"+suffix),url="https://"+node.get("url"))
        node.clear()
    assert result.keys()==counts.keys(), counts.keys()-result.keys()
    return [result[k] for k in sorted(result)]


def demand(data):
    total=Counter()
    for r in data:
        n=int(r["count"])
        demand=0
        for term in r["ports"].split("+"):
            count,ports=term.split("*")
            demand+=int(count)
            total[ports]+=int(count)*n
        assert demand==int(r["uops"])
    return total


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    rows=Path(sys.argv[1]).read_text().splitlines()[2:]
    counts=Counter(form(r) for r in rows if r.startswith("v"))
    assert len(rows)==77 and sum(counts.values())==74
    data=lookup(Path(sys.argv[2]),counts)
    total=demand(data)
    print(len(counts),"forms",sum(total.values()),"vector uops",dict(total),file=sys.stderr)
    w=csv.DictWriter(sys.stdout,fieldnames=data[0],lineterminator="\n")
    w.writeheader()
    w.writerows(data)

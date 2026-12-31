"""Compare host-side residuals, projected raw keys, completed pools and queries."""
import json
from pathlib import Path
import sys

def read(file):
    for line in file.open():
        if not line.endswith("\n"):
            continue
        f=line.split()
        if len(f)!=3 or not f[0].isdigit() or not f[2].isdigit():
            continue
        pos,name,h=f
        kind,layer=name.rsplit("-",1)
        yield int(pos),int(layer),kind,int(h)

def differences(ref, host):
    values = {(pos,l,k):h for pos,l,k,h in read(ref)}
    end = max(i for i,_,_ in values)
    result = {}
    for pos,l,k,h in read(host):
        if pos>=end and end<4095:
            break
        # The reference crops the last layer to requested output rows.
        if k=="l_last" and l==39 and pos<4095:
            assert values[pos,l,k] == 0
            continue
        row = result.setdefault(k, dict(count=0, different=0, missing=0, first=[]))
        row["count"]+=1
        v = values.get((pos,l,k))
        if v is None:
            row["missing"]+=1
        elif h!=v:
            row["different"]+=1
            if len(row["first"])<3:
                row["first"].append([pos,l])
    return result

if __name__ == "__main__":
    print(json.dumps(differences(*map(Path,sys.argv[1:])),indent=2))

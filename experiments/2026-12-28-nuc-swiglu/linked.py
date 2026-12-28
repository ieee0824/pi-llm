"""Find the three actual activation loops in the linked PE image."""
import csv
from collections import Counter
from pathlib import Path
import sys

import cost


def linked(dis):
    found = {}
    for _,addr,body in cost.bodies(dis.read_text()):
        c=Counter(row.split()[0] for row in body)
        if (c["vdivps"],c["vcvttps2dq"])==(4,2):
            key,elements="wide2",32
        elif (c["divps"],c["cvttps2dq"],c["mulps"])==(2,1,11):
            key,elements="sse",4
        elif (c["cvttss2si"],c["divps"],c["mulps"])==(16,8,40):
            key,elements="efi",16
        else:
            continue
        assert key not in found, (key,addr)
        found[key]=cost.report(key,addr,body,elements)
    assert found.keys()=={"wide2","sse","efi"}
    return [found[k] for k in ("efi","sse","wide2")]


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    # Keep estimates from the isolated object separate from the linked loops.
    cost.WORK=Path(sys.argv[2])
    rows=linked(Path(sys.argv[1]))
    with (cost.WORK/"gate-loops.csv").open("w",newline="") as out:
        writer=csv.DictWriter(out,fieldnames=rows[0],lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)

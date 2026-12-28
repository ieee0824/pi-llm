"""Analytical arithmetic/load lower bounds using uops.info Tiger Lake data."""
from collections import Counter
import csv

from measure import HERE,csv_text


def table():
    with (HERE/"forms.csv").open() as f:
        forms=list(csv.DictReader(f))
    with (HERE/"linked.csv").open() as f:
        linked=list(csv.DictReader(f))
    for r in linked:
        name=r["name"]
        n=int(name[-1])
        width="ZMM" if name.startswith("z") else "YMM"
        units=2 if width=="ZMM" else 1
        byte="byte" in name
        # Broadcast memory operands add one load. Add only their execution
        # component here and count the actual load operands separately.
        ops=Counter({"VPDPBUSD" if byte else "VPDPWSSD":16*n,
                     "VPSRLW":4, "VPSLLD" if byte else "VPSRAD":n if byte else 2*n,
                     "VPANDD":int(r["ands"]), "VPADDD":3*n,"VPSUBD":n,
                     "VCVTDQ2PS":n, "VMULPS":2*n,"VADDPS":n})
        execution=Counter()
        for opcode,count in ops.items():
            ports={x["ports"].split("+")[0] for x in forms if
                   x["form"].split()[0].removesuffix("_EVEX")==opcode and
                   f"({width}," in x["form"]}
            assert len(ports)==1
            execution[next(iter(ports))]+=count
        if units==2:
            tight=execution["1*p0"]
            other=execution["1*p05"]
        else:
            tight=execution["1*p01"]
            other=execution["1*p015"]
        assert tight==16*n+4+(5 if byte else 6)*n and other==4*n+(8 if byte else 12)
        dual=(tight+other)/(2 if units==2 else 3)
        alu=max(tight/(1 if units==2 else 2),dual)
        # Exclude software prefetch, scalar pointer increments and branches.
        loads=5+18*n
        lower=max(alu,loads/2)/units
        mca=float(r["cycles_per_8"])
        yield dict(name=name,vnni=16*n,restricted=tight,flexible=other,loads=loads,
                   actual_rows=units*8,op_floor_8=round(alu/units,4),load_floor_8=loads/(2*units),
                   combined_floor_8=round(lower,4),mca_8=mca,below_floor=int(mca<lower))


if __name__=="__main__":
    print(csv_text(table()),end="")

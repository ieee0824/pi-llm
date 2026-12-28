"""Static floors for the integer + float portion. Excludes scalar loop overhead."""
from collections import Counter
import csv
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/"2026-12-28-nuc-3b-25"))
import forms
from measure import csv_text


def chosen():
    for form in forms_for_earlier():
        if "(ZMM," in form and form.startswith(("VPDPWSSD ", "VPSRLW ", "VPSRAD ", "VPANDD ",
            "VPSUBD ", "VPADDD ", "VCVTDQ2PS ", "VMULPS ", "VADDPS ")):
            yield form
    yield "VPSHUFB (ZMM, ZMM, ZMM)"


forms_for_earlier = forms.forms


def floors():
    with (HERE/"forms.csv").open() as stream:
        measurements = list(csv.DictReader(stream))
    assert {item["form"] for item in measurements} == set(chosen())
    with (HERE/"linked.csv").open() as stream:
        linked = {r["name"]:r for r in csv.DictReader(stream)}
    for n in range(1,5):
        for name in ("zwordpf","zswappf"):
            r = linked[name+str(n)]
            swap = name == "zswappf"
            ops = dict(VPDPWSSD=16*n, VPSRLW=0 if swap else 4, VPSHUFB=4 if swap else 0,
                       VPSRAD=n if swap else 2*n, VPANDD=int(r["ands"]), VPADDD=3*n, VPSUBD=n,
                       VCVTDQ2PS=n, VMULPS=2*n, VADDPS=n)
            loads = 5+18*n
            assert int(r["vnni"])==16*n and int(r["prefetch"])==3
            pressure = Counter()
            for opcode,count in ops.items():
                ports, = {v["ports"].split("+")[0] for v in measurements
                          if v["form"].split()[0]==opcode}
                pressure[ports] += count
            assert sum(pressure.values())==sum(ops.values())
            p0,p5,both = (pressure[k] for k in ("1*p0","1*p5","1*p05"))
            assert p0 == (21*n if swap else 22*n+4)
            assert p5 == (4 if swap else 0) and both == (16 if swap else 12)+4*n
            floor = max(p0,p5,(p0+p5+both)/2,loads/2)
            yield dict(width=n,loop=r["name"],instructions=r["instructions"],mca_uops=r["uops"],
                       p0=p0,p5=p5,p05=both,loads=loads,core_cycles_per_16_floor=floor,
                       mca_cycles_per_16=r["cycles"])


if __name__ == "__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    if len(sys.argv)>1:
        forms.forms = chosen
        forms.get(Path(sys.argv[1]))
    else:
        print(csv_text(floors()),end="")

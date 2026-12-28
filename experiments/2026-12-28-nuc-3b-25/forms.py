"""Subset of the uops.info TGL data matching linked EVEX instructions."""
import csv
from pathlib import Path
import sys
from xml.etree import ElementTree as ET


def forms():
    for width, reg in ((8,"YMM"),(16,"ZMM")):
        b = f"M32_1to{width}"
        for parts, names in [
            ((reg,reg,reg), "VPDPBUSD VPDPWSSD VPANDD VPADDD VPXORD VMULPS VADDPS"),
            ((reg,reg,b), "VPDPBUSD VPDPWSSD VPSUBD VMULPS"),
            ((reg,reg,"I8"), "VPSRLW VPSRAD VPSLLD"),
            ((reg,reg), "VCVTDQ2PS"),
            ((reg,"M32"), "VPBROADCASTD"),
            ((reg,f"M{width*32}"), "VMOVUPS"),
        ]:
            for name in names.split():
                suffix = "_EVEX" if width == 8 and name not in ("VPANDD","VPXORD") else ""
                yield f"{name}{suffix} ({', '.join(parts)})"


def get(path):
    want = set(forms())
    found = {}
    for _, ins in ET.iterparse(path):
        if ins.tag != "instruction":
            continue
        name = ins.get("string")
        if name in want and ins.get("evex") == "1":
            data = ins.find("architecture[@name='TGL']/measurement")
            if data is not None:
                zero = "_same_reg" if name.startswith("VPXORD") else ""
                latency = sorted({prefix+("<=" if entry.get(attr+"_is_upper_bound") else "")+entry.get(attr)
                    for entry in data.findall("latency") for prefix, attr in
                    (("","cycles"+zero),("addr","cycles_addr"),("mem","cycles_mem")) if entry.get(attr)})
                found[name] = (name,data.get("uops"+zero),data.get("ports"+zero,""),"/".join(latency),
                    data.get("TP_loop"+zero),data.get("TP_unrolled"+zero),"https://"+ins.get("url"))
        ins.clear()
    if found.keys()!=want:
        raise ValueError(sorted(want-found.keys()))
    w = csv.writer(sys.stdout,lineterminator="\n")
    w.writerow(("form","uops","ports","latency_or_addr_cycles","loop_cpi","unrolled_cpi","source"))
    w.writerows(found[k] for k in sorted(found))


if __name__=="__main__":
    get(Path(sys.argv[1]))

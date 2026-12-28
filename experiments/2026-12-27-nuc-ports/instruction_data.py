"""Extract only the instruction forms used for the Tiger Lake comparison."""
import csv
from pathlib import Path
import sys
from xml.etree import ElementTree as ET

forms = {
    "YMM, YMM, YMM": "VPMADDWD VPAND VPANDN VPADDD VPADDW VPXOR VPMADDUBSW VPSHUFB VPUNPCKLBW VPUNPCKLWD VPOR VPERMD VMULPS VADDPS VPSUBD",
    "YMM, YMM, I8": "VPSRLW VPSLLW VPSRAD VPSHUFD",
    "YMM, M32": "VPBROADCASTD VBROADCASTSS",
    "YMM, M16": "VPBROADCASTW",
    "YMM, XMM": "VPBROADCASTD VPMOVSXBW VPMOVZXBW",
    "YMM, M128": "VPMOVSXBW VPMOVZXBW",
    "YMM, YMM": "VCVTDQ2PS",
    "YMM, M256": "VMOVDQU VMOVUPS",
    "YMM, YMM, M256": "VPADDD VPAND VADDPS",
    "YMM, YMM, M128, I8": "VINSERTI128",
    "R32": "NEG",
    "M256, YMM": "VMOVDQU VMOVUPS",
    "XMM, M128": "VMOVDQU",
    "XMM, R32": "VMOVD",
    "R32, XMM": "VMOVD",
    "XMM, R64": "VMOVQ",
    "R64, XMM": "VMOVQ",
    "R64, I8": "SHR SHL ADD CMP",
    "R64, I32": "ADD",
    "R64": "DEC INC LEA_B_I LEA_IS_D32",
    "R32, R32": "XOR_31",
    "R32, M32": "MOV SUB",
    "Rel8": "JMP JZ JNZ",
    "Rel32": "JMP JNB JZ JNZ",
    "R64, R64": "AND_21 ADD_01 CMP_39",
    "R64, R64, R64": "PEXT",
}
wanted = {name+" ("+args+")" for args, names in forms.items() for name in names.split()}
found = {}
for _, node in ET.iterparse(Path(sys.argv[1])):
    if node.tag != "instruction":
        continue
    name = node.get("string")
    if name in wanted and node.get("evex") != "1":
        m = node.find("architecture[@name='TGL']/measurement")
        if m is not None:
            # The sole scalar XOR in these loops is the zero idiom.
            same = name == "XOR_31 (R32, R32)"
            suffix = "_same_reg" if same else ""
            lat = sorted({prefix+("<=" if entry.get(attr+"_is_upper_bound") else "")+entry.get(attr)
                          for entry in m.findall("latency")
                          for prefix, attr in [("", "cycles"+suffix), ("addr", "cycles_addr"), ("mem", "cycles_mem"),
                                               ("index", "cycles_addr_index" if name.startswith("LEA") else "_")]
                          if entry.get(attr)})
            found[name] = (name, m.get("uops"+suffix), m.get("ports"+suffix, ""), "/".join(lat),
                           m.get("TP_loop"+suffix), m.get("TP_unrolled"+suffix), "https://"+node.get("url"),
                           m.get("uops_retire_slots"+suffix), "same" if same else "default")
    node.clear()
w = csv.writer(sys.stdout, lineterminator="\n")
w.writerow(("form","uops","ports","latency_or_addr_cycles","loop_cpi","unrolled_cpi","source","retire_slots","operands"))
w.writerows(found[k] for k in sorted(found))
if found.keys() != wanted:
    sys.exit("missing "+str(wanted-found.keys()))

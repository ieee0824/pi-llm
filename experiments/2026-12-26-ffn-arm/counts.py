from pathlib import Path
import re
import sys
text = Path(sys.argv[1]).read_text()
symbols = {s:int(a,16) for a,s in re.findall(r"^([0-9a-f]+) <(\w+)>:",text,re.M)}
print("kernel code_B n entry normal_loop last_loop exit total_A32 up_load_B")
for name in ("base","four","move","paired"):
    def delta(a,b):
        def addr(s):
            return symbols[name+("_"+s if s else "")]
        x=addr(b)-addr(a)
        assert x%4==0
        return x//4
    for n in (256,4608):
        width=8 if name=="base" else 32
        entry=delta("","loop")
        regular=delta("loop","out")
        last=regular if name=="base" else regular-delta("loop","body")+2
        epilogue=delta("out","end") if name=="base" else delta("out","ret")
        assert epilogue==4
        print(name,4*delta("","end"),n,entry,regular,last,epilogue,
              entry+regular*(n//width-1)+last+epilogue,n*(4 if name=="move" else 8))

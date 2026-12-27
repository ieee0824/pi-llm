"""Specialize the unchanged span1 source in a private staging directory."""
from pathlib import Path
import sys

dst = Path(sys.argv[1])
src = Path('ja/sarashina')
plane = (src / 'gemv4qwenplane.qasm').read_text()
wrapper = (src / 'gemv4qwenspan1.qasm').read_text()

def once(s, old, new):
    assert s.count(old) == 1, old
    return s.replace(old, new)

lead = once(plane, '    fmul r2, ra8, r3\n    .if WIDTH == 2\n        fmul r3, ra9, r3\n    .else\n        nop',
            '    mov r3, NORM; fmul r2, ra8, r3\n    .if WIDTH == 2\n        fmul r3, ra9, r3\n    .else\n        fmul r0, ra0+PART0, r3')
lead = once(lead, '.if !EARLY\n            fmul r0, ra0+PART0+off, NORM', '.if 0\n            fmul r0, ra0+PART0+off, NORM')
lead = once(lead, '.elseif EARLY\n                    fadd SUM0+off, SUM0+off, r0; fmul r0, ra1+PART0+off, r3; ldtmu0',
            '.elseif 1\n                    fadd SUM0+off, SUM0+off, r0; fmul r0, ra1+PART0+off, r3; ldtmu0')
branch = once(lead, '.if FILL && tail == 0 && slot == SLOTS-1\n                brr -, :group\n            .endif\n            fsub r0', '.if tail == 0 && slot == SLOTS-1\n                brr -, :group\n            .endif\n            fsub r0')
branch = once(branch, '.if tail == 0 && !FILL\n        brr -, :group', '.if 0\n        brr -, :group')
for name, code in [('span1',plane),('lead',lead),('leadbranch',branch)]:
    (dst / f'{name}.qasm').write_text(wrapper.replace('.include "gemv4qwenplane.qasm"',code))

"""Create a separate, deterministic activation fixture and two-width test."""
import random
import struct
import sys
from pathlib import Path

dst = Path(sys.argv[1])
r = random.Random(12261745)
with (dst / 'new.bin').open('wb') as out:
    for _ in range(24):
        values = [r.randint(-8192,8192)/4096 for _ in range(2*896)]
        for j in range(0,len(values),32):
            values[j:j+3] = [0.,1.,-1.]
        out.write(struct.pack('<1792f',*values)*2)
        out.write(bytes(2*4864*4))  # down not exercised
s = (dst/'round_test.go').read_text()
assert '../../../build/qwen-ffn-redesign/inputs.bin' in s
(dst/'round_test.go').write_text(s.replace('../../../build/qwen-ffn-redesign/inputs.bin','new.bin'))
f = dst/'single_test.go'
s = f.read_text()
assert 'verifyStreams(t, "lead", false, 1)' in s
s = s.replace('verifyStreams(t, "lead", false, 1)', 'verifyStreams(t, "shortback", true, 2)')
s = s.replace('for id := range 192 {','for id := range 192 {\n if id%16 != 0 && id%16 != 15 {continue}')
s = s.replace('if !slices.Equal(want, got)', 'if c0.fpadd != c1.fpadd || c0.fpmul != c1.fpmul || c0.unif != c1.unif || c0.steps <= c1.steps || !slices.Equal(want, got)')
f.write_text(s)

"""Compare the independent x86 host run with the QEMU protocol log."""
from pathlib import Path
import re
import sys

if not __debug__:
    raise RuntimeError("assertions must be enabled")
path = Path(sys.argv[1]) if len(sys.argv) > 1 else Path(__file__).resolve().parent
host = (path/"exact-host.log").read_text()
vm = (path/"vm-avx2.log").read_text()
off = (path/"vm-fallback.log").read_text()
assert "test result: ok. 1 passed;" in host
assert all("NUC PASS" in log and "--- PASS: TestNucExactVM" in log for log in [vm, off])
assert "AVX2 0 0 0 772 0" in off
assert "LOADED QW41 965310528 100689bc" in vm
frames = re.findall(r"^.*?\b(INPUT .*|TOKEN .*|DONE .*)$", host, re.M)
reference = frames[:frames.index("DONE eos")+1]
assert reference*3 == frames
expected = [reference, reference, [*reference[:12], "DONE limit"], reference]
cases = re.findall(r"^INPUT .*?^DONE \w+$", vm, re.M | re.S)
for j, (case, want) in enumerate(zip(cases, expected, strict=True)):
    lines = [s for s in case.splitlines() if s.startswith(("INPUT ", "TOKEN ", "DONE "))]
    assert lines == want, (j, lines[:2])
    assert f"PREFIX {52 if j == 2 else 0}\n" in case
    print(f"case={j+1} positions={len(lines)-2} {lines[-1]} ids scores and bytes match x86")
print("SSE2 fallback and AVX2 restoration counts verified by TestNucExactVM")

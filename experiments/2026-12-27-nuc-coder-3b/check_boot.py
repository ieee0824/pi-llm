"""Compare the physical NUC's two boot probes with the x86 host output."""
import re
import sys
from pathlib import Path

from check_vm import frames


def verify(folder):
    host = list(frames((folder/"host3.log").read_text()))
    text = (folder/"boot.log").read_text()
    assert "LOADED QW41 1929527360 1ef377ed" in text
    assert "MODEL QW41 1929527360 1ef377ed pi-avx2-mp" in text
    assert text.strip().endswith("DETACHED")
    cases = list(frames(text))
    assert len(cases) == 2 and cases == host[:2]
    for seq, stats, vectors in zip(cases, re.findall(r"^> (STATS .*)$", text, re.M),
                                    re.findall(r"^> (AVX2 .*)$", text, re.M), strict=True):
        n = len(seq)-2
        inputs = len(seq[0].split())-1
        batches = (inputs+15)//16 + n - 1
        calls = 5*36*batches+n
        rows = 36*(2560+2048+22016+2048)*batches+151936*n
        assert stats == f"STATS 0 0 {calls} 0"
        assert vectors == f"AVX2 {3*calls} {3*calls} {3*calls} 0 {rows}"
        print("boot probe", inputs, "inputs", n, "predictions", calls, "jobs", rows, "rows")


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    verify(Path(sys.argv[1]) if len(sys.argv)>1 else Path(__file__).resolve().parent)

"""Send a replacement accel.rs to stdout. Reading the original is mandatory."""
from pathlib import Path
import subprocess
import sys

here = Path(__file__).resolve().parent
if len(sys.argv) != 3 or sys.argv[1] not in ("four", "paired"):
    sys.exit("candidate.py {four|paired} path/to/accel.rs > separate-copy.rs")
name = sys.argv[1]
src = Path(sys.argv[2]).read_text()
def rust(asm):
    return (asm.replace("{", "{{").replace("}", "}}")
            .replace(".if 1", ".if {early}").replace(".if !1", ".if !{early}"))
base = rust((here/"original.S").read_text())
if src.count(base) != 1:
    sys.exit("unexpected qw_mul_checked, inspect source before integrating")
asm = subprocess.check_output([sys.executable, "make.py"], cwd=here, text=True)
body = asm[asm.index("    .global "+name+"\n"):asm.index(name+"_end:")]
body = "".join(line for line in body.splitlines(True) if not line.startswith(name+"_"))
sys.stdout.write(src.replace(base,rust(body.replace(name,"qw_mul_checked"))))

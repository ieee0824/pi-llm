"""Reproduce static inner-loop counts for this particular release EFI, with LLVM 23."""
import argparse
import hashlib
from pathlib import Path
import re
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from report_dot import EFI, require

# Addresses are inclusive and specific to the measured binary. Split paths
# are flattened in execution order. The final branch stays in the model.
HEAD = (0x14006dae4, 0x14006db8c)
ACC = (0x14006da71, 0x14006dade)
LOOPS = {
    "twin": [(0x1400692e0, 0x14006956b)],
    "digits-8": [HEAD, (0x14006db92, 0x14006dc8b), ACC],
    "digits-4": [HEAD, (0x14006dc90, 0x14006ddbe), ACC],
    "fallback": [(0x14006dae4, 0x14006db10), (0x14006da30, 0x14006dade)],
    "seed": [(0x140010c50, 0x140010e76)],
    "scales-seed": [(0x140012b20, 0x140012d4a)],
    "scales-inline": [(0x140012550, 0x1400127c6)],
}


def inspect(image, tools):
    require(hashlib.sha256(image.read_bytes()).hexdigest() == EFI, "different binary")
    cmd = [tools/"llvm-objdump", "-d", "--no-show-raw-insn", "--x86-asm-syntax=intel", image]
    asm = subprocess.check_output(cmd, text=True)
    code = {int(m[1], 16): re.sub(r"^(j[a-z]+)\s+.*", r"\1 .loop", m[2].split("#")[0].strip())
            for m in re.finditer(r"^([0-9a-f]+):[ \t]+(.+)$", asm, re.MULTILINE)}
    print("path,blocks,instructions,uops,dpbusd512,dpwssd512,block_rthroughput_per_8x32")
    for name, spans in LOOPS.items():
        instr = []
        for lo, hi in spans:
            require(lo in code and hi in code, "missing code")
            instr.extend(op for address, op in code.items() if lo <= address <= hi)
        source = ".intel_syntax noprefix\n.loop:\n" + "\n".join(instr) + "\n"
        args = [tools/"llvm-mca", "-mtriple=x86_64", "-mcpu=tigerlake", "-iterations=100",
                "-resource-pressure=false", "-instruction-info=false"]
        result = subprocess.check_output(args, input=source, text=True)
        fields = dict(x.split(":", 1) for x in result.splitlines() if ":" in x)
        require(int(fields["Instructions"]) == len(instr)*100, "missed instruction")
        # Four zmm byte dot instructions or eight word dots cover 256 products.
        byte, word = (sum(bool(re.match(op + r"\s+zmm", x)) for x in instr)
                      for op in ("vpdpbusd", "vpdpwssd"))
        blocks = 1 if name.startswith("digits-") or name == "fallback" else 4
        require(byte*64 + word*32 == blocks*256, "dot coverage")
        print(name, blocks, len(instr), int(fields["Total uOps"])//100, byte, word,
              round(float(fields["Block RThroughput"])/blocks, 3), sep=",")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("image", type=Path)
    parser.add_argument("llvm_bin", type=Path)
    args = parser.parse_args()
    inspect(args.image, args.llvm_bin)

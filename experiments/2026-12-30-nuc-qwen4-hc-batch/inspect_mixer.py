"""Verify both HC inner loops and the partials crossing CPU-state guards."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-block4"))
from inspect_loops import image, require


def inspect(asm):
    kernels = {}
    lines = asm.splitlines()
    index = {int(row.split(":")[0], 16): i for i, row in enumerate(lines)
             if re.match(r"^[0-9a-f]+:", row)}
    for b in image.loops(asm, max_span=240):
        ops = Counter(op for _, op, _ in b)
        if (ops["vpdpbusd"] in (20, 40) and ops["vcvtph2ps"] == 2
                and ("dec", "r11") == b[-2][1:]):
            label = "q8"
            n = ops["vpdpbusd"] // 10
            accumulator, count, base = "vfmadd231ps", 4*n, "rax"
            require(ops["vmulps"] == 2*n and ops["vpermps"] == count,
                    "review Q8 scales")
            w = [arg for _, op, arg in b if op == "vmovdqu64" and "zmmword ptr [rdx" in arg]
            require(len(w) == 8 and any((op, v) == ("add", "rdx, 0x200") for _, op, v in b),
                    "review Q8 weight stride")
            byte_count = 512 + 2*16  # bytes + two sets of 8 FP16 scales
        elif (ops["vaddpd"] in (2, 4) and ops["vpmovzxwd"] == ops["vpslld"] == 1
              and ("vpmovzxwd", f"ymm{ops['vaddpd']}, xmmword ptr [r8]") == b[0][1:]):
            label = "bf16"
            n = ops["vaddpd"]
            accumulator, count, base = "vaddpd", n, "r10"
            require(ops["vbroadcastss"] == ops["vmulps"] == ops["vcvtps2pd"] == n
                    and not any("fmadd" in op for op in ops)
                    and any((op, v) == ("add", "r8, 0x10") for _, op, v in b),
                    "review FP32 products and ordered FP64 sums")
            sequence = [op for _, op, _ in b if op in ("vmulps", "vcvtps2pd")]
            require(sequence == ["vmulps", "vcvtps2pd"] * n, "product conversion order")
            byte_count = 16
        else:
            continue
        dest = [arg.split(",")[0] for _, op, arg in b if op == accumulator]
        require(len(dest) == len(set(dest)) == count and all(d.startswith("zmm") for d in dest),
                "unexpected partials")
        require(not any(op.startswith("call") or re.search(r"\brsp\b", arg)
                        for _, op, arg in b), "review calls or direct stack operands")
        # Look for the same unreduced vectors in the external scratch
        # on the incoming and outgoing partial paths of this kernel.
        i, j = index[b[0][0]], index[b[-1][0]]
        before = "\n".join(lines[i-155:i])
        after = "\n".join(lines[j+1:j+155])
        restored = set()
        for k in range(count):
            offset = f" + {64*k:#x}" if k else ""
            mem = re.escape(f"zmmword ptr [{base}{offset}]")
            loads = list(re.finditer(r"\bvmov\w+\s+(zmm\d+), " + mem, before))
            load = loads[-1] if loads else None
            require(load and re.search(r"\bvmov\w+\s+" + mem + ", " + load[1] + r"\b", after),
                    f"partial store/load {label} x{n}, offset {offset}")
            restored.add(load[1])
        require(restored == set(dest), "partial accumulator coverage")
        key = f"{label}_{n}"
        require(key not in kernels, "duplicate loop")
        kernels[key] = dict(start=hex(b[0][0]), end=hex(b[-1][0]), static=len(b),
                            instructions=dict(sorted(ops.items())), partial_bytes=count*64,
                            weight_bytes_per_step=byte_count, rsp_operands=0)
    require(set(kernels) == {"q8_2", "q8_4", "bf16_2", "bf16_4"}, "missing HC loops")
    return kernels


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("efi", type=Path)
    a = p.parse_args()
    asm = subprocess.check_output(["llvm-objdump", "-d", "--no-show-raw-insn", "-M", "intel",
                                   a.efi], text=True)
    print(json.dumps(dict(sha256=hashlib.sha256(a.efi.read_bytes()).hexdigest(),
                          kernels=inspect(asm)), indent=2, sort_keys=True))

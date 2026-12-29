"""Check the build-time sigmoid cutoff and inspect the actual x64 image offline."""
import argparse
from collections import Counter
import hashlib
import os
from pathlib import Path
import re
import struct
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[2]
FLAG = "cargo:rustc-cfg=q4_midpoint"
START = 0x32000000
GROUPS = (0x42d20000 - START) >> 15


def require(condition, message):
    if not condition:
        raise ValueError(message)


def sample(bits):
    # Give the builder a valid, single-entry directory without calling libm.
    group = (bits >> 31) * GROUPS + (((bits & 0x7fffffff) - START) >> 15)
    tail = 4 * GROUPS - group
    return (bytes(4 * (group + 1)) + struct.pack("<I", 1) * tail +
            struct.pack("<H", ((bits & 32767) << 1) | 1))


def profiles(path):
    env = {k:v for k,v in os.environ.items() if not k.startswith(("NUC_", "CARGO_FEATURE_"))}
    cases = [
        ("absent", None, False),
        ("measured-local", path.read_bytes(), True),
        ("near-positive", sample(0x409b38c5), True),
        ("near-negative", sample(0xbab1a5c7), True),
        ("far-positive", sample(0x3f800000), False),
        ("far-negative", sample(0xbf800000), False),
        ("outer", sample(0x42ca0000), True),
    ]
    with tempfile.TemporaryDirectory() as tmp:
        folder = Path(tmp)
        binary, fixture = folder / "builder", folder / "table.bin"
        subprocess.run(["rustc", "+nightly-2026-02-12", "--edition", "2021", "-O",
                        ROOT / "nuc/build.rs", "-o", binary], check=True)
        for name, blob, expected in cases:
            local = dict(env, OUT_DIR=tmp, CARGO_FEATURE_QWEN4="1")
            if blob is not None:
                fixture.write_bytes(blob)
                local["NUC_Q4_LIBM"] = str(fixture)
            output = subprocess.check_output([binary], env=local, text=True)
            require((FLAG in output.splitlines()) == expected, name)
            require((folder / "q4-math.bin").read_bytes() == (blob or b""), "changed profile")
            print(name, "midpoint filter", int(expected))
    print("profile", hashlib.sha256(path.read_bytes()).hexdigest())


def image(path):
    text = subprocess.check_output(["llvm-objdump", "-d", "--no-show-raw-insn", "-M",
                                    "intel", path], text=True)
    ops = re.findall(r"^\s*[a-fA-F0-9]+:\s+(\w+)", text, re.M)
    sites = [i for i,op in enumerate(ops) if op == "xrstor64"]
    require(sites and all(ops[i+1] == "ldmxcsr" and any(
        ops[j:j+2] == ["xsave64","stmxcsr"] for j in range(i+2, i+7)) for i in sites),
        "inspect restore/check order")
    # The exact compiler is pinned. If code generation changes, find and
    # inspect the polynomial in the new image before revising this check.
    require(ops.count("vcvttpd2dq")==1, "ambiguous sigmoid range reduction")
    start=ops.index("vcvttpd2dq")
    stop=ops.index("vcvtpd2ps", start)
    section=Counter(ops[start:stop+1])
    require(section["vmulpd"]==14 and section["vaddpd"]==13 and
            section["vpabsq"]==1 and not any(op.startswith(("vfm", "vfnm")) for op in section),
            "inspect sigmoid multiply/add or mask")
    print("image", hashlib.sha256(path.read_bytes()).hexdigest())
    print("restore/readback sites",len(sites))
    print("sigmoid section", dict(sorted(section.items())))


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("profile", type=Path)
    p.add_argument("efi", type=Path)
    args = p.parse_args()
    profiles(args.profile)
    image(args.efi)

#!/bin/bash
# Run in the project root. Reads frozen development traces, then the Q8 head.
set -euo pipefail
cd "$(dirname "$0")/../.."
d=${1:?diagnostics directory}
m=${Q4_CACHE:?verified Cache model directory}
w=build/nuc/qwen-moe
exp=experiments/2026-12-30-nuc-qwen4-serving
src="$w/llama-e7cf044795a45a80a7882f2399a462ab7135e521"
lib="$PWD/$w/llama-out/bin"
/usr/bin/clang++ -std=c++17 -O2 -ffp-contract=off -Wall -Wextra -Werror -I"$src/ggml/include" \
  "$exp/head.cpp" -L"$lib" -Wl,-rpath,"$lib" -lggml-cpu -lggml-base -o "$d/head"
python3 -I -B - "$d" "$exp" "${2:-intervals}" <<'PY' | "$d/head" "$m/Qwen4-35B-A3B-Q4_K_M-00003-of-00003.gguf"
import sys
sys.path.insert(0, sys.argv[2])
from drift import Path, require, tensors, VOCAB
d = Path(sys.argv[1])
pos, index = {"intervals": (115, 39), "platform": (136, 3)}[sys.argv[3]]
ref, rust = [dict(tensors(d / (name + ".bin"))) for name in ("mac", "rust")]
for name in ("hc_norm", "hc_gate"):
    key = pos, 40, name, 1
    require(ref[key].tobytes() == rust[key].tobytes(), "earlier divergence")
    sys.stdout.buffer.write(ref[key])
sys.stdout.buffer.write(ref[pos, 40, "result_norm", 1])
sys.stdout.buffer.write(rust[pos, 40, "hc_mixed", 1])
for name in ("all.f32", "rust.f32"):
    with (d / name).open("rb") as src:
        src.seek(index*VOCAB*4)
        sys.stdout.buffer.write(src.read(VOCAB*4))
PY

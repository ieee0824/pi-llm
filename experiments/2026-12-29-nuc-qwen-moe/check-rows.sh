#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
exp=experiments/2026-12-29-nuc-qwen-moe
w=build/nuc/qwen-moe
src="$w/llama-e7cf044795a45a80a7882f2399a462ab7135e521"
lib="$PWD/$w/llama-out/bin"
test -f "$lib/libggml-cpu.dylib"
/usr/bin/clang++ -std=c++17 -O2 -Wall -Wextra -Werror -I"$src/ggml/include" \
  -c "$exp/ggml_rows.cpp" -o "$w/ggml_rows.o"
rustc +nightly-2026-02-12 --edition 2021 -O "$exp/compare_rows.rs" \
  -C link-arg="$w/ggml_rows.o" -L "$lib" -l ggml-cpu -l ggml-base -l c++ \
  -C link-arg="-Wl,-rpath,$lib" -o "$w/compare_rows"
"$w/compare_rows"

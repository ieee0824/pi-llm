#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
out=build/nuc/qwen-moe/lossless
src=experiments/2026-12-29-nuc-qwen4-lossless
mkdir -p "$out"
prefix=${ZSTD_PREFIX:-/opt/homebrew/opt/zstd}
"${CXX:-c++}" -std=c++17 -Wall -Wextra -Werror -O3 -fPIC -shared \
    -I"$prefix/include" "$src/codec.cpp" -L"$prefix/lib" -lzstd -o "$out/codec.so"

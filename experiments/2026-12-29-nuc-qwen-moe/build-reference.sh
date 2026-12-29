#!/bin/bash
# Build the pinned CPU reference in an ignored directory. Does not fetch a
# model. CMAKE may point to a private installation of CMake 3.20 or newer.
set -euo pipefail
cd "$(dirname "$0")/../.."
exp=experiments/2026-12-29-nuc-qwen-moe
work=build/nuc/qwen-moe
revision=e7cf044795a45a80a7882f2399a462ab7135e521
src="$work/llama-$revision"
out="$work/llama-out"
mkdir -p "$work"
if [[ ! -d "$src/.git" ]]; then
    mkdir "$src"
    git -C "$src" init -q
    git -C "$src" remote add origin https://github.com/ggml-org/llama.cpp.git
    git -C "$src" fetch --depth=1 --no-tags origin "$revision"
    git -C "$src" checkout --detach "$revision"
fi
test "$(git -C "$src" rev-parse HEAD)" = "$revision"
git -C "$src" diff --quiet HEAD --
test -z "$(git -C "$src" ls-files --others --exclude-standard)"
"${CMAKE:-cmake}" -S "$src" -B "$out" -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=ON \
    -DGGML_METAL=OFF -DGGML_BLAS=OFF -DGGML_ACCELERATE=OFF -DGGML_OPENMP=OFF \
    -DGGML_CCACHE=OFF -DLLAMA_OPENSSL=OFF -DLLAMA_BUILD_TESTS=OFF \
    -DLLAMA_BUILD_EXAMPLES=OFF -DLLAMA_BUILD_TOOLS=OFF -DLLAMA_BUILD_SERVER=OFF \
    -DLLAMA_BUILD_APP=OFF -DLLAMA_BUILD_COMMON=OFF
"${CMAKE:-cmake}" --build "$out" --target llama -j1
/usr/bin/clang++ -std=c++17 -O2 -Wall -Wextra -Werror -I"$src/include" -I"$src/ggml/include" \
    "$exp/reference.cpp" -L"$out/bin" -Wl,-rpath,"$PWD/$out/bin" -lllama -lggml -lggml-base -o "$work/reference"

#!/bin/bash
# Build and run an isolated numerical witness, never a deployable guest.
set -euo pipefail
a=$(dirname "$0")
w=build/nuc/qwen-moe
d="$w/smp/scores"
l="$w/llama-e7cf044795a45a80a7882f2399a462ab7135e521"
: "${Q4_CACHE:?Set Q4_CACHE}"
test -f "$d/ids"
python3 -I -B $a/host.py "$d/rust"
clang -O3 -I"$l/ggml/include" -c "$a/dot.c" -o "$d/dot.o"
export SARA_ASSETS="$PWD/build/qwen/assets" NUC_Q4_LIBM="$PWD/$w/rounding/math.bin" CARGO_NET_OFFLINE=true
export RUSTFLAGS="-C target-cpu=native -C link-arg=$PWD/$d/dot.o -L native=$PWD/$w/llama-out/bin -l ggml-cpu -l ggml-base -C link-arg=-Wl,-rpath,$PWD/$w/llama-out/bin"
cargo +nightly-2026-02-12 build --locked --release -j1 --example qwen4-host --manifest-path "$d/rust/nuc/Cargo.toml" --features qwen4 --target-dir "$d/cache" >"$d/build.log" 2>&1 || { tail -15 "$d/build.log";exit 1; }
DIAG=1 "$d/cache/release/examples/qwen4-host" 1 "$d/host.f32" "$d/host.log" < "$d/ids" 2>"$d/runtime"
shasum -a 256 "$d/host.f32"

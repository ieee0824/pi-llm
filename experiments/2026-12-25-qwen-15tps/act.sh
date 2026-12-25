#!/bin/bash
# Reuse the exact same full-vocabulary Go/Accelerate reference as qwenpack.
set -euo pipefail
cd "$(dirname "$0")/../.."
src=experiments/2026-12-25-qwen-15tps
old=experiments/2026-12-25-qwen-10tps
dst=build/qwen-15tps/_act
mkdir -p "$dst" build/qwen-15tps/arm-test
cp cmd/qwenpack/{reference,product_darwin,product_other}.go "$dst/"
sed 's/^func main() {/func replayMain() {/' "$old/lookup.go" > "$dst/replay.go"
cp "$src"/{act,signed,factor,sparse,columns,three,gate_data}.go "$dst/"
go build -tags qwact -buildvcs=false -o "$dst/check" "./$dst"
"$dst/check" "$@"

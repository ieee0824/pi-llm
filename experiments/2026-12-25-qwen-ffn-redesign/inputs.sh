#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-25-qwen-ffn-redesign
old=experiments/2026-12-25-qwen-10tps
dst=build/qwen-ffn-redesign/_inputs
mkdir -p "$dst"
cp cmd/qwenpack/{reference,product_darwin,product_other}.go "$dst/"
sed 's/^func main() {/func replayMain() {/' "$old/lookup.go" > "$dst/replay.go"
cp "$p/inputs.go" "$dst/"
go run -buildvcs=false -tags ffncheck "./$dst"

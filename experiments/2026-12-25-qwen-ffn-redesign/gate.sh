#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-25-qwen-ffn-redesign
old=experiments/2026-12-25-qwen-10tps
dst=build/qwen-ffn-redesign/_gate
mkdir -p "$dst"
sed '/gate := r.linear(key("mlp.gate_proj.weight"), a, d)/a\
        chooseFF(l,gate)
' cmd/qwenpack/reference.go > "$dst/reference.go"
test "$(grep -c 'chooseFF(l,gate)' "$dst/reference.go")" = 1
cp cmd/qwenpack/{product_darwin,product_other}.go "$dst/"
sed 's/^func main() {/func replayMain() {/' "$old/lookup.go" > "$dst/replay.go"
cp "$p/gate.go" "$p/shift.go" "$dst/"
go run -buildvcs=false -tags ffngate "./$dst" "$@"

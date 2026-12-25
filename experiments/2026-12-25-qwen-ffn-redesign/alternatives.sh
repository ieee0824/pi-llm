#!/bin/bash
# Offline reference. No firmware, USB device or evaluation holdout required.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-25-qwen-ffn-redesign
root=build/qwen-ffn-redesign
mkdir -p "$root"
src=$(mktemp -d "$root/alternative.XXXXXX")
old=experiments/2026-12-25-qwen-10tps
sed -e '/down := r.linear(key("mlp.down_proj.weight"), gate, q.F)/i\
        filterHidden(r,l,a,gate)
' -e '/down := r.linear(key("mlp.down_proj.weight"), gate, q.F)/a\
        filterResidual(l,x,a,down)
' cmd/qwenpack/reference.go > "$src/reference.go"
test "$(grep -c 'filterHidden(' "$src/reference.go")" = 1
test "$(grep -c 'filterResidual(' "$src/reference.go")" = 1
cp cmd/qwenpack/{product_darwin,product_other}.go "$src/"
sed 's/^func main() {/func replayMain() {/' "$old/lookup.go" > "$src/replay.go"
cp "$p/alternatives.go" "$p/cache.go" "$src/"
go run -buildvcs=false -tags ffnalternatives "./$src" "$@"

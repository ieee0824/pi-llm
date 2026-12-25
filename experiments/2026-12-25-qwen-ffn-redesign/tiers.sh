#!/bin/bash
# No model or production source is modified. SpAx-inspired reference only.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-25-qwen-ffn-redesign
root=build/qwen-ffn-redesign
mkdir -p "$root"
src=$(mktemp -d "$root/tier.XXXXXX")
old=experiments/2026-12-25-qwen-10tps
sed -e '/down := r.linear(key("mlp.down_proj.weight"), gate, q.F)/i\
        filterHidden(r,l,a,gate)
' -e '/down := r.linear(key("mlp.down_proj.weight"), gate, q.F)/a\
        filterResidual(l,x,a,down)
' -e 's/product(x, w, y, n, m, k)/tierProduct(key,x,w,y,n,m,k)/' cmd/qwenpack/reference.go > "$src/reference.go"
test "$(grep -c 'tierProduct(key,' "$src/reference.go")" = 1
test "$(grep -c 'filterHidden(' "$src/reference.go")" = 1
test "$(grep -c 'filterResidual(' "$src/reference.go")" = 1
cp cmd/qwenpack/{product_darwin,product_other}.go "$src/"
sed 's/^func main() {/func replayMain() {/' "$old/lookup.go" > "$src/replay.go"
sed 's/^func main() {/func alternativeMain() {/' "$p/alternatives.go" > "$src/alternatives.go"
cp "$p"/{tiers,tiers_test,cache}.go "$src/"
go test -buildvcs=false -count=1 -tags ffnalternatives "./$src" >&2
go run -buildvcs=false -tags ffnalternatives "./$src"

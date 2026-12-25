#!/bin/bash
# Frozen prompts. Use the same dense prefix and no branch-B prompts.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-25-qwen-ffn-redesign
root=build/qwen-ffn-redesign
mkdir -p "$root"
src=$(mktemp -d "$root/splitdraft.XXXXXX")
old=experiments/2026-12-25-qwen-10tps
sed -e '/down := r.linear(key("mlp.down_proj.weight"), gate, q.F)/i\
        selectBlock(l,gate)\
        filterHidden(r,l,a,gate)
' -e '/down := r.linear(key("mlp.down_proj.weight"), gate, q.F)/a\
        filterResidual(l,x,a,down)
' cmd/qwenpack/reference.go > "$src/reference.go"
for h in selectBlock filterHidden filterResidual;do test "$(grep -c "$h(" "$src/reference.go")" = 1;done
cp cmd/qwenpack/{product_darwin,product_other}.go "$src/"
sed 's/^func main() {/func replayMain() {/' "$old/lookup.go" > "$src/replay.go"
sed -e 's/^func main() {/func alternativeMain() {/' -e '/ref.forward(ex.IDs, 1)/i\
            collect=size
' "$p/alternatives.go" > "$src/alternatives.go"
test "$(grep -c 'collect=size' "$src/alternatives.go")" = 1
cp "$p"/{splitdraft,splitdraft_test,cache}.go "$src/"
go test -buildvcs=false -count=1 -tags ffnalternatives "./$src" >&2
go run -buildvcs=false -tags ffnalternatives "./$src"

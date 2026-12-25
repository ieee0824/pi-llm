#!/bin/bash
# Mac reference only. SVD uses the same Accelerate installation as SGEMM.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-25-qwen-ffn-redesign
root=build/qwen-ffn-redesign
mkdir -p "$root"
src=$(mktemp -d "$root/subspace.XXXXXX")
old=experiments/2026-12-25-qwen-10tps
sed -e '/gate := r.linear(key("mlp.gate_proj.weight"), a, d)/i\
        project(l,a)
' -e '/down := r.linear(key("mlp.down_proj.weight"), gate, q.F)/i\
        filterHidden(r,l,a,gate)
' -e '/down := r.linear(key("mlp.down_proj.weight"), gate, q.F)/a\
        filterResidual(l,x,a,down)
' cmd/qwenpack/reference.go > "$src/reference.go"
for h in project filterHidden filterResidual;do test "$(grep -c "$h(" "$src/reference.go")" = 1;done
cp cmd/qwenpack/{product_darwin,product_other}.go "$src/"
sed 's/^func main() {/func replayMain() {/' "$old/lookup.go" > "$src/replay.go"
sed -e 's/^func main() {/func alternativeMain() {/' -e '/panic("calibration shape")/,+1 {
    /}/a\
                trainBasis(l,a[len(a)-size*d:])
}' "$p/alternatives.go" > "$src/alternatives.go"
test "$(grep -c 'trainBasis(' "$src/alternatives.go")" = 1
cp "$p"/{subspace_darwin,subspace_test,cache}.go "$src/"
go test -buildvcs=false -count=1 -tags ffnalternatives "./$src" >&2
go run -buildvcs=false -tags ffnalternatives "./$src"

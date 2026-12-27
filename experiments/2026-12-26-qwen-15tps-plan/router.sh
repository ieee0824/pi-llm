#!/bin/bash
# Independent macOS forward on previously generated, fixed token histories.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
t=experiments/2026-12-25-qwen-10tps
a=build/qwen-goal/_router
mkdir -p "$a"
cp cmd/qwenpack/{product_other,product_darwin,data,refine_data}.go "$a/"
# Observe the residual after a whole layer. Only the local study copy has
# this callback. Reject a stale hook if the reference implementation moves.
awk '{
    print
    if (/^type reference struct [{]$/) {print "layerObserver func(int, []float32)"; fields++}
    if (prior) {
        if ($0 != "\t\t}") exit 1
        print "if r.layerObserver != nil { r.layerObserver(l+1, x[(n-tail)*d:]) }"
        prior=0; hits++
    }
    if (/x\[i\] \+= down\[i\]/) prior=1
} END { if (fields!=1 || hits!=1) exit 1 }' cmd/qwenpack/reference.go > "$a/reference.go"
sed 's/^func main() {/func priorLookup() {/' "$t/lookup.go" > "$a/replay.go"
cp "$t"/study*.go "$a/"
sed 's/^func main() {/func priorStudy() {/' "$t/study.go" > "$a/study.go"
sed -e '/^func routeRows(/s/style int) \[\]routeEvent/style int, adjust ...func(int, []float32)) []routeEvent/' \
    -e '/^[[:space:]]*soft(logits)$/a\
    if len(adjust)>0 {adjust[0](t,logits)}
' -e '/^[[:space:]]*for k, id := range opts {/i\
    opts = append(opts, extraCandidates(pre, ids, probs)...)
' -e '/^[[:space:]]*soft(logits)$/i\
    applyDraftPenalty(draftRule, s.Kind, s.Top[:t+1], net.Out, logits)
' "$t/study_route.go" > "$a/study_route.go"
grep -q 'opts = append(opts, extraCandidates' "$a/study_route.go"
test "$(grep -c 'applyDraftPenalty(draftRule' "$a/study_route.go")" = 1
test "$(grep -c 'adjust\[0\](t,logits)' "$a/study_route.go")" = 1
for f in "$p"/router/*.go;do cp "$f" "$a/";done
if [[ ${1:-} == test ]];then
    exec go test -buildvcs=false -count=1 -tags qwenstudy ./"$a"
fi
go build -buildvcs=false -tags qwenstudy -o build/qwen-goal/router ./"$a"
exec build/qwen-goal/router "$@"

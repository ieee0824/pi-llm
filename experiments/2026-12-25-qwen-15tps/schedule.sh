#!/bin/bash
# Reuse the existing frozen draft study and the QW41 forward, with local
# caches produced by the 10 t/s experiment. No Pi confirmation prompts.
set -euo pipefail
cd "$(dirname "$0")/../.."
dir=experiments/2026-12-25-qwen-15tps
old=experiments/2026-12-25-qwen-10tps
out=build/qwen-15tps/_schedule
mkdir -p "$out"
cmp build/qwen-10tps/broad6-top2-more-8-512.bin "$old/assets/search-draft.bin"
cmp build/qwen-10tps/route-broad6-top2-more-8-512-3.bin "$old/assets/route.bin"
cp cmd/qwenpack/{reference,product_other,product_darwin,data,refine_data}.go "$out/"
sed 's/^func main() {/func replayMain() {/' "$old/lookup.go" > "$out/replay.go"
cp "$old"/study*.go "$out/"
sed 's/^func main() {/func priorStudy() {/' "$old/study.go" > "$out/study.go"
cp "$dir"/{schedule,depth,causal,frozen,hint,mac_check}.go "$out/"
go build -tags qwenstudy -buildvcs=false -o "$out/schedule" "./$out"
"$out/schedule" "$@"

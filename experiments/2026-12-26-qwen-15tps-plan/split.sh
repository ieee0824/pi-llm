#!/bin/bash
# Use the existing proposal study's Go data generators. No model is loaded.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
t=experiments/2026-12-25-qwen-10tps
b=build/qwen-goal/split
mkdir -p "$b"
shasum -a 256 -c "$p/heldout.sha256"
cp cmd/qwenpack/{reference,product_other,product_darwin,data,refine_data}.go "$b/"
sed 's/^func main() {/func replayMain() {/' "$t/lookup.go" > "$b/replay.go"
cp "$t"/study*.go "$b/"
cp "$p/split_test.go.in" "$b/split_test.go"
go test -buildvcs=false -count=1 -v -tags qwenstudy -run '^TestGoalSplit$' "./$b"

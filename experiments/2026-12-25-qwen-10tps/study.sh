#!/bin/bash
# Share the existing independent Go/Accelerate forward, without changing
# qwenpack or the default build. No files are written to the Pi.
set -euo pipefail
cd "$(dirname "$0")/../.."
d=experiments/2026-12-25-qwen-10tps
w=build/qwen-10tps
mkdir -p "$w/_study"
cp cmd/qwenpack/{reference,product_other,product_darwin,data,refine_data}.go "$w/_study/"
sed 's/^func main() {/func replayMain() {/' "$d/lookup.go" > "$w/_study/replay.go"
cp "$d"/study*.go "$w/_study/"
go build -buildvcs=false -tags qwenstudy -o "$w/study" ./"$w/_study"
"$w/study" "$@"

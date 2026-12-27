#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-ffn-zero
tmp=$(mktemp -d "$p/_src.XXXXXX")
trap 'rm -f "$tmp"/{reference,product_darwin,trace,measure}.go; rmdir "$tmp"' EXIT
cp cmd/qwenpack/{reference,product_darwin}.go "$tmp/"
sed '/^func main() {/,$d' experiments/2026-12-25-qwen-10tps/lookup.go > "$tmp/trace.go"
cp "$p/measure.go" "$tmp/"
go run -buildvcs=false -tags ffnzero "./$tmp"

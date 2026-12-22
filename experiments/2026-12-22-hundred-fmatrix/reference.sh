#!/bin/bash
# From pi-llm, after wmcompress pack all. Only writes to build/.
set -euo pipefail
rev=b52ba87bd58a292bbc0e4b27ebf63a4f06c95a77
base="$PWD/build/hundred-compression"
mkdir -p "$base/fmatrix"
git -C "${1:-../fmatrix}" archive "$rev" -- '*.go' '*.s' go.mod go.sum | tar -xf - -C "$base/fmatrix"
for id in Q4 W50 W75; do
  head -c 128 ja/hundred/validation.u16 | "$base/score" inputs "$base/$id.bin" > "$base/$id.input"
done
main="$PWD/experiments/2026-12-22-hundred-fmatrix/reference.go"
(cd "$base/fmatrix" && go run -buildvcs=false "$main") > "$base/fmatrix.csv"
cat "$base/fmatrix.csv"

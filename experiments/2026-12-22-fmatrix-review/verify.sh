#!/bin/bash
# Run from the pi-llm root, using a local FMatrix checkout. Writes only to build/.
set -euo pipefail
F=${1:-../fmatrix}
rev=b52ba87bd58a292bbc0e4b27ebf63a4f06c95a77
base="$PWD/build/fmatrix-review"
mkdir -p "$base/source"
git -C "$F" archive "$rev" -- '*.go' '*.s' go.mod go.sum tools/pixel 'results/pi-v25-*.csv' 'results/pi-v27-*.csv' results/v25-profile.csv results/v27-candidates.csv results/wm-length results/wm-math results/pixel-dev-\* results/pi-v33-greedy-dev.csv results/pixel-greedy-dev.csv | tar -xf - -C "$base/source"
export GOMAXPROCS=2 GOFLAGS=-buildvcs=false
FM_REVIEW_RESULTS="$base/source/results" go test -v -count=1 ./experiments/2026-12-22-fmatrix-review
go build -o "$base/review" ./experiments/2026-12-22-fmatrix-review
"$base/review" prepare
model="$PWD/build/more-prose/New-42"
(
 cd "$base/source"
 FMATRIX_TEST_W2="$model" go test -count=1 . ./internal/wm
 go build -o "$base/strict" ./build/_pixel
 "$base/strict" quality dev "$model" w8 w4 w4g32 mixed w8-16 w6-16 w4-16 > "$base/quality.csv"
 "$base/strict" greedy dev "$model" 雨 32 fp32 w8 w4 > "$base/greedy.csv"
)
"$base/review" audit
"$base/review" trees

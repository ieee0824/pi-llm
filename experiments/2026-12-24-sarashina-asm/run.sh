#!/bin/bash
# Run from the pi-llm root with the original weights and the same FMatrix revision as the Mac evaluator.
set -euo pipefail
study=experiments/2026-12-24-sarashina-asm
out=build/sarashina/asm-bf16
mkdir -p "$out"
dest=$(mktemp -d "$out/run.XXXXXXXX")
echo "output=$dest"
(
  cd build/sarashina/0.5b
  shasum -a 256 -c <<'HASH'
3d886d5ba826134c408fee95666240ae2dc1372e944b7521c8448d4def08502f  model-00001-of-00001.safetensors
008293028e1a9d9a1038d9b63d989a2319797dfeaa03f171093a57b33a3a8277  tokenizer.model
HASH
)
export GOCACHE="${GOCACHE:-$PWD/build/gocache}"
export SDKROOT="${SDKROOT:-/Library/Developer/CommandLineTools/SDKs/MacOSX.sdk}"
src=$dest/mac
mkdir -p "$src/cmd/mix"
git -C "${1:-../fmatrix}" archive b52ba87bd58a292bbc0e4b27ebf63a4f06c95a77 -- '*.go' '*.s' go.mod go.sum | tar -xf - -C "$src"
for f in experiments/2026-12-22-sarashina-fmatrix/src/*.go; do
  if [[ "${f##*/}" != main.go ]]; then cp "$f" "$src/cmd/mix/"; fi
done
cp experiments/2026-12-22-sarashina-mixed/src/*.go "$study/asm_bf16.go" "$src/cmd/mix/"
(cd "$src" && go build -buildvcs=false -tags=sarafm -o ../model ./cmd/mix)
"$dest/model" asm-bf16 "$dest" | tee "$dest/run.log"

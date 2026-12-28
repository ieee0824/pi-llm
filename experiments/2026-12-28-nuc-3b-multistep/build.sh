#!/bin/bash
# Stage only the original estimator, QW41 packer and Accelerate helpers.
set -euo pipefail
cd "$(dirname "$0")/../.."
here=experiments/2026-12-28-nuc-3b-multistep
base=experiments/2026-12-27-nuc-15-exact
pi=experiments/2026-12-25-qwen-10tps
out=build/nuc/multistep/trainer
mkdir -p "$out"
cp "$here/fit.go" cmd/qwenpack/product_darwin.go "$out/"
{
    printf 'package main\nimport ("math"; "math/rand/v2"; "slices"; "cmp"; "encoding/binary"; "fmt")\n'
    sed -n '/^func unit(/,/^}/p; /^func initMat(/,/^}/p; /^type adamState struct/,/^}/p; /^func (a \*adamState) step(/,/^}/p; /^func transData(/,/^}/p; /^func soft(/,/^}/p' "$pi/study_mlp.go"
    sed -n '/^func (c \*corpus) fit(/,/^}/p; /^func pack(/,/^}/p' "$base/train.go"
} > "$out/ops.go"
go build -buildvcs=false -p 1 -tags=nuc_multistep -o "$out/fit" "$out/"{fit,ops,product_darwin}.go
"$out/fit" test

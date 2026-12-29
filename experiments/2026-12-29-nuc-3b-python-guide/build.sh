#!/bin/bash
# Build one local trainer only. No modification to the original guides.
set -euo pipefail
cd "$(dirname "$0")/../.."
exp=experiments/2026-12-29-nuc-3b-python-guide
base=experiments/2026-12-27-nuc-15-exact
pi=experiments/2026-12-25-qwen-10tps
out=build/nuc/3b-body-pair/python-guide/trainer
mkdir -p "$out"
cp "$exp/fit.go" cmd/qwenpack/product_darwin.go "$out/"
{
    printf 'package main\nimport ("math"; "math/rand/v2"; "slices"; "cmp"; "encoding/binary"; "fmt")\n'
    sed -n '/^func unit(/,/^}/p; /^func initMat(/,/^}/p; /^type adamState struct/,/^}/p; /^func (a \*adamState) step(/,/^}/p; /^func transData(/,/^}/p; /^func soft(/,/^}/p' "$pi/study_mlp.go"
    sed -n '/^type corpus struct/,/^}/p; /^func (c \*corpus) fit(/,/^}/p; /^func pack(/,/^}/p' "$base/train.go"
} > "$out/ops.go"
export GOMAXPROCS=2 GOPROXY=off
go build -p 1 -buildvcs=false -tags=nuc_pyguide -o "$out/fit" "$out/"{fit,ops,product_darwin}.go

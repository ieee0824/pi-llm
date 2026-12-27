#!/bin/bash
# Reuse the Pi training primitives. The Mac teacher needs MLX and Metal.
set -euo pipefail
cd "$(dirname "$0")/../.."
exp=experiments/2026-12-27-nuc-15-exact
old=experiments/2026-12-25-qwen-10tps
stage=build/nuc/exact15/train
mkdir -p "$stage"
cp cmd/qwenpack/product_darwin.go "$exp/train.go" "$stage/"
# Keep the original prompts, optimizer, softmax and matrix transpose.
{
    printf 'package main\nimport ("math"; "math/rand/v2")\n'
    sed -n '/^func teacherPrompts()/,/^}/p' "$old/study_teacher.go"
    sed -n '/^func unit(/,/^}/p; /^func initMat(/,/^}/p; /^type adamState struct/,/^}/p; /^func (a \*adamState) step(/,/^}/p; /^func transData(/,/^}/p; /^func soft(/,/^}/p' "$old/study_mlp.go"
} > "$stage/ops.go"
export GOMAXPROCS=2 VECLIB_MAXIMUM_THREADS=2
go build -tags=nucdraft -buildvcs=false -o "$stage/train" "$stage/"{train,product_darwin,ops}.go
"$stage/train" "$stage" inputs
python3 -B -u "$exp/teacher.py" "$stage"
"$stage/train" "$stage" fit

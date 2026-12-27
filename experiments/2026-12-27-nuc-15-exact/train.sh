#!/bin/bash
# Reuse the Pi training primitives. The Mac teacher needs MLX and Metal.
set -euo pipefail
cd "$(dirname "$0")/../.."
exp=experiments/2026-12-27-nuc-15-exact
old=experiments/2026-12-25-qwen-10tps
profile=${1:-1.5b}
case "$profile" in
  1.5b) stage=build/nuc/exact15/train; width=1536 ;;
  3b) stage=build/nuc/coder3b/train; width=2048 ;;
  *) echo 'usage: train.sh [1.5b|3b] [all|inputs|teacher|fit]' >&2; exit 2 ;;
esac
mkdir -p "$stage"
cp cmd/qwenpack/product_darwin.go "$exp/train.go" "$stage/"
# Keep the original prompts, optimizer, softmax and matrix transpose.
{
    printf 'package main\nimport ("math"; "math/rand/v2")\n'
    printf 'const width = %d\nconst profile = "%s"\n' "$width" "$profile"
    sed -n '/^func teacherPrompts()/,/^}/p' "$old/study_teacher.go"
    sed -n '/^func unit(/,/^}/p; /^func initMat(/,/^}/p; /^type adamState struct/,/^}/p; /^func (a \*adamState) step(/,/^}/p; /^func transData(/,/^}/p; /^func soft(/,/^}/p' "$old/study_mlp.go"
} > "$stage/ops.go"
export GOMAXPROCS=2 VECLIB_MAXIMUM_THREADS=2
go build -tags=nucdraft -buildvcs=false -o "$stage/train" "$stage/"{train,product_darwin,ops}.go
case "${2:-all}" in
    inputs|all) "$stage/train" "$stage" inputs ;;
    teacher|fit) ;;
    *) echo 'unknown training phase' >&2; exit 2 ;;
esac
if [[ ${2:-all} == all || ${2:-} == teacher ]]; then
    python3 -B -u "$exp/teacher.py" "$stage" "$profile"
fi
if [[ ${2:-all} == all || ${2:-} == fit ]]; then
    "$stage/train" "$stage" fit
fi

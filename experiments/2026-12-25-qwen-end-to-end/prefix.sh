#!/bin/bash
# Inputs on stdin go to the QEMU guest only. No USB or SD paths here.
set -euo pipefail
cd "$(dirname "$0")/../.."
root=$PWD
here=experiments/2026-12-25-qwen-end-to-end
out=build/qwen-end-to-end
image=${1:-build/qwen-15tps/read2/boot/kernel.img}
[[ $image = /* ]] || image=$root/$image
test -f "$image" && test -f build/qwen/boot/model.sfm || exit 1
case ${2:-prefix} in
  prefix) input=prefix.txt ;;
  suffix) input=suffix.txt; out=$out/suffix ;;
  *) echo "expected prefix or suffix" >&2; exit 2 ;;
esac
total=$(wc -l < "$here/$input")
mkdir -p "$out"
for name in fresh reuse; do
  sim=$(mktemp -d "$out/sim.XXXXXX")
  mkdir -p "$sim/build/qwen/boot"
  ln -s "$image" "$sim/build/qwen/boot/kernel.img"
  ln -s "$root/build/qwen/boot/model.sfm" "$sim/build/qwen/boot/model.sfm"
  set -- --qwen --trace --length 3
  if [[ $name == reuse ]]; then set -- "$@" --reuse; fi
  (cd "$sim" && { cat "$root/$here/$input"; echo /quit; } |
    "$root/build/pillm" dev sim "$@") | tee "$sim/trace.log"
  test "$(grep -c 'RESULT ' "$sim/trace.log")" -eq "$total"
  cp "$sim/trace.log" "$out/$name.log"
done

#!/bin/bash
# The existing sim subcommand resolves paths relative to cwd.
set -euo pipefail
cd "$(dirname "$0")/../.."
export LC_ALL=C
name=${1:?variant name}
b="$PWD/build/qwen-goal"
old="$PWD/experiments/2026-12-25-qwen-trio-penalty/sim"
client="$PWD/build/pillm"
model="$PWD/build/qwen/boot/model.sfm"
image="$b/$name/boot/kernel.img"
test -s "$image"
sim=$(mktemp -d "$b/$name/qemu.XXXXXX")
for dir in qwen qwen-trio-penalty; do
  dst="$sim/build/$dir/boot"
  mkdir -p "$dst"
  ln -s "$image" "$dst/kernel.img"
  ln -s "$model" "$dst/model.sfm"
done
cd "$sim"
for k in 1.00 1.20; do
  log=ones-$k.log
  "$client" dev sim --qwen --trace --length 7 --repeat-penalty="$k" --repeat-ngram=4 1111111111 > "$log" 2>&1
  grep 'QEMU ready .*model=be34a60c layout=qw41' "$log"
  test "$(grep -c '^TOKEN ' "$log")" -eq 7
  rows='/^INPUT /{print} /^TOKEN /{print $1,$2,$3,$4,$5,$6} /^RESULT /{print $1,$2}'
  cmp <(awk "$rows" "$old/$log") <(awk "$rows" "$log")
  echo "$name $k matches both IDs and score words, $sim/$log"
done

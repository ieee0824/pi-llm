#!/bin/bash
# QEMU executes the CPU fallback. GPU correctness is covered separately.
set -euo pipefail
cd "$(dirname "$0")/../.."
root=$PWD
out=build/qwen-ffn-redesign
name=${1:-row}
here=experiments/2026-12-25-qwen-ffn-redesign
prompts=experiments/2026-12-25-qwen-end-to-end/prefix.txt
kind=sim
tag=
length=3
if [[ ${2:-} == --confirm ]]; then
    prompts="$here/confirm.txt"
    kind=confirm
    tag=confirm-
    length=4
elif [[ $# -gt 1 ]]; then
    echo 'usage: sim.sh NAME [--confirm]' >&2
    exit 2
fi
image="$out/$name/boot/kernel.img"
if [[ $name == qwen-trio-ffn || $name == qwen-trio-ffn-span ]]; then
    image=build/$name/boot/kernel.img
    mkdir -p "$out/$name"
fi
test -f "$image"
test -f build/qwen/boot/model.sfm
sim=$(mktemp -d "$out/sim.XXXXXX")
mkdir -p "$sim/build/qwen/boot"
ln -s "$root/$image" "$sim/build/qwen/boot/kernel.img"
ln -s "$root/build/qwen/boot/model.sfm" "$sim/build/qwen/boot/model.sfm"
(cd "$sim" && { cat "$root/$prompts"; echo /quit; } |
  "$root/build/pillm" dev sim --qwen --trace --reuse --length "$length") | tee "$sim/trace.log"
test "$(grep -c '^RESULT ' "$sim/trace.log")" -eq "$(wc -l < "$prompts")"
grep -q 'model=be34a60c layout=qw41' "$sim/trace.log"
cp "$sim/trace.log" "$out/$name/$kind.log"
awk '/^PREFIX / || /^INPUT /{print} /^TOKEN /{print $1,$2,$3,$4,$5,$6} /^RESULT /{print $1,$2}' "$sim/trace.log" > "$out/$name/${tag}tokens.txt"
if [[ "$name" != read2 ]]; then
    cmp "$out/read2/${tag}tokens.txt" "$out/$name/${tag}tokens.txt"
fi

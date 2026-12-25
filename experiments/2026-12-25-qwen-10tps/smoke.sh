#!/bin/bash
# Run with an idle Pi already carrying the QW41 C model. Only the
# RAM image is replaced. No SD access or model download is requested.
set -euo pipefail
cd "$(dirname "$0")/../.."
d=experiments/2026-12-25-qwen-10tps
z=experiments/2026-12-25-qwen-5tps
out=${1:?provide an output directory}
tag=${2:-trio}
case "$tag" in
    trio|trio-recall) ;;
    *) echo 'choose trio or trio-recall' >&2; exit 2 ;;
esac
mkdir -p "$out"
for item in cross 512 repeat sample42; do
    if [[ -e "$out/$tag-$item.log" ]]; then
        echo "Refusing to replace $tag-$item.log" >&2; exit 1
    fi
done
{
    ./build/pillm dev run --if-changed "build/qwen-$tag/boot/kernel.img"
    cat "$d"/{holdout,holdout2,holdout3}.txt |
        ./build/pillm dev chat --qwen --keep-open --trace --length 48
} > "$out/$tag-cross.log" 2>&1
./build/pillm dev chat --qwen --keep-open --trace --length 512 < "$z/long.txt" > "$out/$tag-512.log" 2>&1
prompt='Write a C function that squares an int. Code only.'
for item in sample42 repeat; do
    if [[ $item = sample42 ]]; then
        printf '%s\n' "$prompt" "$prompt" | ./build/pillm dev chat --qwen --keep-open --trace --reuse --length 24 --sample=42
    else
        printf '%s\n' "$prompt" "$prompt" | ./build/pillm dev chat --qwen --keep-open --trace --reuse --length 24
    fi > "$out/$tag-$item.log" 2>&1
done
./build/pillm dev status

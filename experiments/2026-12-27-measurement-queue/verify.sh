#!/bin/bash
# Replay the archived measurements. Never start a worker or open a device.
set -euo pipefail
export LC_ALL=C
cd "$(dirname "$0")/../.."
p=experiments/2026-12-27-measurement-queue
study=experiments/2026-12-26-qwen-15tps-plan
refs=experiments/2026-12-25-qwen-trio-penalty/device/dev
mkdir -p build
work=$(mktemp -d build/verify-queue.XXXXXX)
echo "9d349d16207e4f8af71705caf4dd2986ead278a7c4b195156d8959e18c695c47  $p/device.tar.gz" | shasum -a 256 -c -
tar -xzf "$p/device.tar.gz" -C "$work"
go build -buildvcs=false -o "$work/compare" experiments/2026-12-25-qwen-10tps/compare.go
for i in 1 2 3 4; do
    "$work/compare" -strict "$refs/$i-D.log" "$work/old/$i-D.log" "$work/joinadd/$i-D.log"
done > "$work/strict.txt"
"$work/compare" -strict "$work/joinadd/1-D.log" "$work/first/1-D.log" >> "$work/strict.txt"
"$work/compare" -strict "$work/joinadd/warm.log" "$work/second/short.log" "$work/third/short.log" >> "$work/strict.txt"
test "$(cat "$work/first/order.txt")" = 1-D
test ! -e "$work/first/2-D.log"
for block in old joinadd tuned first second third; do
    crc=a4827d68
    if [[ $block == old ]]; then crc=616d01b8; fi
    for step in current before after; do
        grep -q "^source=ram image_crc=$crc model_bytes=309012032 model_crc=be34a60c valid=true phase=idle " "$work/$block/$step.txt"
    done
    grep -q '^mode=Y gpu_checked=true .* layout=qw41$' "$work/$block/after.txt"
done
grep -q '^plan only action=keep ' "$work/final-plan.txt"
bash "$study/analyze.sh"
build/qwen-goal/measure "$work/old" "$work/joinadd" | cmp - "$p/measure.tsv"
echo "Queue traces and measurements OK. Details in $work/strict.txt"

#!/bin/bash
# Keep the full unedited --trace lines for offline checks. Omit transient
# USB progress, filesystem paths and redundant per-question diff reports.
set -euo pipefail
cd "$(dirname "$0")/../.."
export LC_ALL=C COPYFILE_DISABLE=1
p=$PWD/experiments/2026-12-26-qwen-15tps-plan
b=$PWD/build/qwen-goal
mkdir -p "$p/device" "$b/saved"
if (( $# == 0 )); then echo 'supply complete block names' >&2;exit 1;fi
for block in "$@";do
    [[ $block =~ ^[a-z0-9-]+$ ]]
    archive=$p/device/$block.tar.gz
    [[ ! -e $archive ]]
    test -s "$b/device/$block/after.txt"
    "$b/measure" -tokenizer build/asm-comparison/qwen-0.5b "$b/device/$block" > "$b/$block-original.tsv"
    extra=()
    if grep -q ' stage=final ' "$b/device/$block/image.txt";then
        extra=(boot.log)
        if grep -q '/Users/' "$b/device/$block/boot.log"; then exit 1; fi
    fi
    (cd "$b/device/$block"; tar -cf - before.txt after.txt order.txt image.txt warm.log ${extra[@]+"${extra[@]}"} [0-9]*-[AD].log | gzip -n > "$archive")
    mkdir "$b/saved/$block"
    tar -xzf "$archive" -C "$b/saved/$block"
    "$b/measure" "$b/saved/$block" >"$b/$block-replay.tsv"
    cmp "$b/$block-original.tsv" "$b/$block-replay.tsv"
    echo "$block OK"
done

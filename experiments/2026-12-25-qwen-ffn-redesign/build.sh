#!/bin/bash
# Separate kernels, same unmodified model and proposal files. No USB.
set -euo pipefail
cd "$(dirname "$0")/../.."
name=${1:-row}
root=build/qwen-ffn-redesign
work="$root/work"
base=experiments/2026-12-25-qwen-10tps/assets
src=ja/sarashina
feat=$(sed -n 's/^QW_SEARCH := //p' "$src/qwen.mk")
feat+=,qwen-overlap-ff,qwen-vgate,qwen-early-mul,qwen-plane-qkv,qwen-plane-o
flags=(QW_BRANCH=1 QW_BURST=1 QW_STREAM=4 QW_PIPE=1 QW_FLOW=1 QW_SHARE_KV=1 QW_TRIO=1 QW_ISSUE=2 QW_SETUP=3 QW_LOOP=1 QW_READ=2)
variant=${name#widths-}
if [[ $variant == price-* ]]; then
    feat+=,qwen-pricing
    variant=${variant#price-}
fi
if [[ $variant == suf[123]-* ]]; then
    flags+=(QW_SUFFIX_READ="${variant:3:1}")
    variant=${variant#*-}
fi
if [[ $variant == edge-* ]]; then
    flags+=(QW_EDGE=2)
    variant=${variant#edge-}
fi
if [[ $variant == vfp-* ]]; then
    feat+=,qwen-gate-run
    variant=${variant#vfp-}
fi
if [[ $variant == up-* ]]; then
    feat+=,qwen-row-up
    variant=${variant#up-}
fi
case "$variant" in
    read2) ;;
    gate-run|gate-bank)
        feat+=,qwen-gate-run
        if [[ $variant == gate-bank ]]; then feat+=,qwen-stage-ff; fi ;;
    spill2|spillwide2)
        if [[ $variant == spillwide2 ]]; then flags+=(QW_SPILL8=1); fi
        feat+=,qwen-row,qwen-row-stage,qwen-row-spill
        flags+=(QW_ROW=2 QW_LATCH=octave) ;;
    span2)
        feat+=,qwen-row,qwen-row-stage,qwen-row-wide
        flags+=(QW_ROW=2 QW_LATCH=octave) ;;
    fuse[123]|fold[123]|sync-fuse[123]|sync-fold[123]|penta[123]|braid[123]|warm2|octave2)
        schedule=${variant#sync-}
        feat+=,qwen-row
        if [[ $schedule == "$variant" && $variant != penta* ]]; then feat+=,qwen-row-stage; fi
        flags+=(QW_ROW="${schedule: -1}" QW_LATCH="${schedule%?}") ;;
    run|run1|run2)
        mask=${name##*run}
        feat+=,qwen-row
        flags+=(QW_ROW=${mask:-3} QW_LINE=2) ;;
    hoist|even|ring6|ring8|mixed|byte|ahead|tile|roll|oct|linear)
        feat+=,qwen-row192,qwen-row-stage
        if [[ $variant == linear ]]; then feat+=,qwen-row-linear; fi
        flags+=(QW_ROW=3 QW_LINE=2 QW_FETCH="$variant") ;;
    stage|stage192|row192)
        if [[ $name == *192 ]]; then feat+=,qwen-row192; fi
        if [[ $name == *stage* ]]; then feat+=,qwen-row-stage; fi
        flags+=(QW_ROW=3 QW_LINE=2) ;;
    line|line1|line2)
        mask=${name##*line}
        feat+=,qwen-row
        flags+=(QW_ROW=${mask:-3} QW_LINE=1) ;;
    row|row1|row2)
        mask=${name##*row}
        feat+=,qwen-row
        flags+=(QW_ROW=${mask:-3}) ;;
    *) echo "unknown variant $name" >&2; exit 2 ;;
esac
if [[ $name == widths-* ]]; then feat+=,qwen-widths; fi
mkdir -p "$work"/{boot,assets} "$root/$name/boot"
(cd "$base" && shasum -a 256 -c SHA256SUMS)
echo "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf  build/qwen/boot/model.sfm" | shasum -a 256 -c -
cp build/qwen/assets/{index.rs,bytes.bin,kinds.bin,merges.bin,offsets.bin,rope.bin,vocab.bin} "$work/assets/"
cp "$base/search-draft.bin" "$work/assets/draft.bin"
cp "$base"/{basis128,query128,route,risk,gate-6144}.bin "$work/assets/"
if [[ ! -e "$work/boot/model.sfm" && ! -L "$work/boot/model.sfm" ]]; then
    ln -s ../../../qwen/boot/model.sfm "$work/boot/model.sfm"
fi
test "$work/boot/model.sfm" -ef build/qwen/boot/model.sfm
make -o "$work/assets/index.rs" qwen-kernel QW="$work" QW_FEATURES="$feat" "${flags[@]}"
cp "$work/boot/kernel.img" "$root/$name/boot/kernel.img"
cp "$work/kernel.elf" "$root/$name/"
echo "$feat" > "$root/$name/features.txt"
shasum -a 256 "$root/$name/boot/kernel.img"

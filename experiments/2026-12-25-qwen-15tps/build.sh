#!/bin/bash
# Build one RAM-only variant without replacing build/qwen{,-trio}.
set -euo pipefail
cd "$(dirname "$0")/../.."
root=build/qwen-15tps
work=$root/work
base=experiments/2026-12-25-qwen-10tps/assets
src=ja/sarashina
feat=$(sed -n 's/^QW_SEARCH := //p' "$src/qwen.mk")
flags=(QW_BRANCH=1 QW_BURST=1 QW_STREAM=4 QW_PIPE=1 QW_FLOW=1 QW_SHARE_KV=1 QW_TRIO=1)
name=${1:?provide variant}
case "$name" in
    trio) ;;
    gate-run|gate-bank|widths-gate-run|widths-gate-bank)
        feat+=,qwen-overlap-ff,qwen-gate-run,qwen-early-mul,qwen-plane-qkv,qwen-plane-o
        flags+=(QW_ISSUE=2 QW_SETUP=3 QW_LOOP=1 QW_READ=2)
        if [[ "$name" == *-bank ]]; then feat+=,qwen-stage-ff; fi
        if [[ "$name" == widths-* ]]; then feat+=,qwen-widths; fi
        ;;
    read2|widths-read2)
        feat+=,qwen-overlap-ff,qwen-vgate,qwen-early-mul,qwen-plane-qkv,qwen-plane-o
        flags+=(QW_ISSUE=2 QW_SETUP=3 QW_LOOP=1 QW_READ=${name##*read})
        if [[ "$name" == widths-* ]]; then feat+=,qwen-widths; fi
        ;;
    zip|widths-zip)
        feat+=,qwen-zip,qwen-vgate,qwen-early-mul,qwen-plane-qkv,qwen-plane-o
        flags+=(QW_ISSUE=2 QW_SETUP=3 QW_LOOP=1)
        if [[ "$name" == widths-* ]]; then feat+=,qwen-widths; fi
        ;;
    factors|widths-factors)
        feat+=,qwen-factors,qwen-vgate,qwen-early-mul,qwen-plane-qkv,qwen-plane-o
        flags+=(QW_ISSUE=2 QW_SETUP=3 QW_LOOP=1)
        if [[ "$name" == widths-* ]]; then feat+=,qwen-widths; fi
        ;;
    channel1|channel2|channel3|widths-channel3)
        feat+=,qwen-overlap-ff,qwen-vgate,qwen-early-mul,qwen-plane-qkv,qwen-plane-o
        flags+=(QW_ISSUE=2 QW_SETUP=3 QW_LOOP=1 QW_CHANNEL=${name##*channel})
        if [[ "$name" == widths-* ]]; then feat+=,qwen-widths; fi
        ;;
    widths) feat+=,qwen-widths ;;
    widths-d) feat+=,qwen-widths,qwen-overlap-ff ;;
    widths-b) feat+=,qwen-widths; flags+=(QW_ISSUE=1) ;;
    issue) flags+=(QW_ISSUE=1) ;;
    six) feat+=,qwen-six; flags+=(QW_LOOP=1) ;;
    three) feat+=,qwen-three ;;
    cross) feat+=,qwen-cross ;;
    overlap) feat+=,qwen-overlap-ff ;;
    eight1|eight2) feat+=,qwen-overlap-ff; flags+=(QW_EIGHT=${name#eight}) ;;
    end1|end2) feat+=,qwen-overlap-ff; flags+=(QW_END=${name#end}) ;;
    setup1|setup2|setup3) feat+=,qwen-overlap-ff; flags+=(QW_SETUP=${name#setup}) ;;
    depth3|try3) feat+=,qwen-$name ;;
    imul) feat+=,qwen-overlap-ff,qwen-imul ;;
    packed) feat+=,qwen-packed8; flags+=(QW_SETUP=3) ;;
    pack-vfp) feat+=,qwen-pack-vfp; flags+=(QW_SETUP=3) ;;
    widths-pack-up|widths-signed-up|pack-up|pack-down|pack-all|signed-up|limit-up|signed-all|limit-all|limit-down|l1-up|l1-down|l1-all|low-up)
        feat+=,qwen-vgate,qwen-early-mul,qwen-plane-qkv,qwen-plane-o
        flags+=(QW_ISSUE=2 QW_SETUP=3 QW_LOOP=1)
        variant=${name#widths-}
        if [[ "$name" == widths-* ]]; then feat+=,qwen-widths; fi
        if [[ "$variant" == pack-* ]]; then feat+=,qwen-pack-vfp
        else feat+=,qwen-${variant%-*}; fi
        if [[ "$name" != *-all ]]; then feat+=,qwen-pack-${name##*-}; fi
        ;;
    spread|widths-spread|carry|scatter)
        feat+=,qwen-overlap-ff,qwen-vgate,qwen-early-mul,qwen-plane-qkv,qwen-plane-o
        issue=3
        if [[ "$name" == carry ]]; then issue=4; fi
        if [[ "$name" == scatter ]]; then issue=5; fi
        flags+=(QW_ISSUE=$issue QW_SETUP=3 QW_LOOP=1)
        if [[ "$name" == widths-spread ]]; then feat+=,qwen-widths; fi
        ;;
    widths-fast|widths-split|widths-short)
        feat+=,qwen-widths,qwen-overlap-ff,qwen-vgate,qwen-early-mul,qwen-plane-qkv,qwen-plane-o
        flags+=(QW_ISSUE=2 QW_SETUP=3 QW_LOOP=1)
        if [[ "$name" != widths-fast ]]; then feat+=,qwen-${name#widths-}; fi
        ;;
    tight|fast|plain|split|split-o|short|short2|prices|price-route)
        if [[ "$name" == prices ]]; then feat+=,qwen-pricing; fi
        if [[ "$name" == split* || "$name" == short* ]]; then feat+=,qwen-$name; fi
        feat+=,qwen-overlap-ff
        flags+=(QW_ISSUE=2 QW_SETUP=3)
        if [[ "$name" != plain ]]; then
            feat+=,qwen-vgate,qwen-early-mul
        fi
        if [[ "$name" != tight ]]; then
            feat+=,qwen-plane-qkv,qwen-plane-o
            flags+=(QW_LOOP=1)
        fi
        ;;
    padded) feat+=,qwen-overlap-ff,qwen-five ;;
    mixed) feat+=,qwen-overlap-ff,qwen-five-mixed ;;
    stage) feat+=,qwen-stage-ff ;;
    mul) feat+=,qwen-overlap-ff,qwen-early-mul ;;
    poly) feat+=,qwen-overlap-ff,qwen-vgate ;;
    vec) feat+=,qwen-overlap-ff,qwen-vgate,qwen-early-mul ;;
    vec-stage) feat+=,qwen-stage-ff,qwen-vgate,qwen-early-mul ;;
    stage-late) feat+=,qwen-stage-ff; flags+=(QW_ISSUE=2) ;;
    widths-stage) feat+=,qwen-widths,qwen-stage-ff ;;
    late) feat+=,qwen-overlap-ff; flags+=(QW_ISSUE=2) ;;
    qkv) feat+=,qwen-overlap-ff,qwen-plane-qkv; flags+=(QW_LOOP=1) ;;
    qkvo) feat+=,qwen-overlap-ff,qwen-plane-qkv,qwen-plane-o; flags+=(QW_LOOP=1) ;;
    ff1|ff2|ff3) feat+=,qwen-$name ;;
    twin) feat+=,qwen-paired-ff ;;
    twin-cross) feat+=,qwen-paired-ff,qwen-cross ;;
    *) echo "Unknown variant $name" >&2; exit 2 ;;
esac
mkdir -p "$work"/{boot,assets} "$root/$name/boot"
(cd "$base" && shasum -a 256 -c SHA256SUMS)
echo "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf  build/qwen/boot/model.sfm" | shasum -a 256 -c -
cp build/qwen/assets/{index.rs,bytes.bin,kinds.bin,merges.bin,offsets.bin,rope.bin,vocab.bin} "$work/assets/"
cp "$base/search-draft.bin" "$work/assets/draft.bin"
cp "$base"/{basis128,query128,route,risk,gate-6144}.bin "$work/assets/"
if [[ "$name" = price-route ]]; then
    cp "$root/route-L3.bin" "$work/assets/route.bin"
    echo "a93a6ddc3a6fc3b63f9c977c33449e0f12a01d28319d737047b6c3b6cb39acce  $work/assets/route.bin" | shasum -a 256 -c -
fi
if [[ ! -e "$work/boot/model.sfm" && ! -L "$work/boot/model.sfm" ]]; then
    ln -s ../../../qwen/boot/model.sfm "$work/boot/model.sfm"
fi
test "$work/boot/model.sfm" -ef build/qwen/boot/model.sfm
make -o "$work/assets/index.rs" qwen-kernel QW="$work" QW_FEATURES="$feat" "${flags[@]}"
cp "$work/boot/kernel.img" "$root/$name/boot/kernel.img"
echo "$feat" > "$root/$name/features.txt"
shasum -a 256 "$root/$name/boot/kernel.img"

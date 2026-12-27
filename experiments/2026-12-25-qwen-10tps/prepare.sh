#!/bin/bash
# Stage the locally trained assets. Share the same QW41 image.
set -euo pipefail
cd "$(dirname "$0")/../.."
case "${1:-}" in
    qwen-trio|qwen-trio-overlap|qwen-trio-stream|qwen-trio-ffn|qwen-trio-ffn-span|qwen-trio-penalty|qwen-trio-tuned|qwen-recall|qwen-trio-recall|qwen-search|qwen-speed|qwen-full|qwen-strict) ;;
    *) echo "usage: $0 qwen-trio|qwen-trio-overlap|qwen-trio-stream|qwen-trio-ffn|qwen-trio-ffn-span|qwen-trio-penalty|qwen-trio-tuned|qwen-recall|qwen-trio-recall|qwen-search|qwen-speed|qwen-full|qwen-strict" >&2; exit 2 ;;
esac
src=experiments/2026-12-25-qwen-10tps/assets
dst=build/$1
(cd "$src" && shasum -a 256 -c SHA256SUMS)
echo "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf  build/qwen/boot/model.sfm" | shasum -a 256 -c -
mkdir -p "$dst"/{assets,boot}
cp build/qwen/assets/{index.rs,bytes.bin,kinds.bin,merges.bin,offsets.bin,rope.bin,vocab.bin} "$dst/assets/"
if [[ $1 = qwen-search || $1 = qwen-recall || $1 = qwen-trio* ]]; then
    cp "$src/search-draft.bin" "$dst/assets/draft.bin"
    cp "$src"/{basis128,query128,route}.bin "$dst/assets/"
else
    cp "$src/draft.bin" "$dst/assets/"
fi
if [[ $1 != qwen-strict && $1 != qwen-full ]]; then
    cp "$src"/{risk,gate-6144}.bin "$dst/assets/"
fi
if [[ ! -e "$dst/boot/model.sfm" && ! -L "$dst/boot/model.sfm" ]]; then
    ln -s ../../qwen/boot/model.sfm "$dst/boot/model.sfm"
fi
if [[ ! "$dst/boot/model.sfm" -ef build/qwen/boot/model.sfm ]]; then
    echo "Unexpected model at $dst/boot/model.sfm" >&2
    exit 1
fi

#!/bin/bash
# After the development comparison, before opening the held-out set.
# No USB: fingerprint the two images, bind the release preset to the winner.
set -euo pipefail
export LC_ALL=C
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
b=build/qwen-goal
winner=${1:?selected variant}
[[ $winner =~ ^[a-z0-9-]+$ && $winner != old ]]
cmp "$b/$winner/boot/kernel.img" build/qwen-trio-tuned/boot/kernel.img
cmp build/qwen/boot/model.sfm build/qwen-trio-tuned/boot/model.sfm
model=$(shasum -a 256 build/qwen/boot/model.sfm | cut -d' ' -f1)
test "$model" == a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf
shasum -a 256 -c "$p/heldout.sha256" >&2
features=$(cat "$b/$winner/features.txt")
test "${features#*,qwen-penalty,}" == "$(sed -n 's/^QW_TUNED := //p' ja/sarashina/qwen.mk)"
printf 'variant\tcrc32\tbytes\tsha256\tmodel_sha256\tfeatures_after_penalty\n'
for v in old "$winner"; do
    img="$b/$v/boot/kernel.img"
    crc=$(bash "$p/image.sh" "$v")
    sha=$(shasum -a 256 "$img"|cut -d' ' -f1)
    n=$(wc -c < "$img" | tr -d ' ')
    extra=-
    if [[ $v != old ]]; then
        extra=${features#*,qwen-penalty,}
        for k in 1.00 1.20; do
            grep -q "^QEMU ready .*image=$crc model=be34a60c layout=qw41$" "$p/sim/$v-ones-$k.log"
        done
    fi
    for pass in 1 2; do
        meta="$b/device/combo$pass-$v/image.txt"
        grep -qx "kernel_bytes=$n sha256=$sha" "$meta"
        grep -qx "variant=$v crc=$crc stage=check pass=$pass order=AD" "$meta"
    done
    printf '%s\t%s\t%s\t%s\t%s\t%s\n' "$v" "$crc" "$n" "$sha" "$model" "$extra"
done

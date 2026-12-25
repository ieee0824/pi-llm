#!/bin/bash
# Isolate the QEMU boot files. No Pi, USB device, or SD access.
set -euo pipefail
cd "$(dirname "$0")/../.."
root="$PWD"
build=build/qwen-15tps
name=${1:?pass a built image name}
case "$name" in
    qwen-zero) image="build/qwen/boot/kernel.img" ;;
    qwen-trio-overlap|qwen-trio-stream|qwen-trio-ffn|qwen-trio-ffn-span) image="build/$name/boot/kernel.img" ;;
    *) image="$build/$name/boot/kernel.img" ;;
esac
test -f "$image"
sim=$(mktemp -d "$build/sim.XXXXXX")
mkdir -p "$sim/build/qwen/boot"
ln -s "$root/$image" "$sim/build/qwen/boot/kernel.img"
ln -s "$root/build/qwen/boot/model.sfm" "$sim/build/qwen/boot/model.sfm"
code='Write a C function that squares an int. Code only.'
sum='1+1は？ 数字だけで答えて。'
(cd "$sim" && printf '%s\n' /status /plan "$sum" '/length 4056' "$sum" '/length 8' "$code" "$code" /quit |
   "$root/build/pillm" dev sim --qwen --trace --reuse --length 4057) | tee "$sim/serial.log"
grep -q 'payload_usb_estimate=0' "$sim/serial.log"
grep -q '質問を短くするか' "$sim/serial.log"
grep -Fq 'text="2"' "$sim/serial.log"
test "$(grep -Fc 'text="```c\n#include <stdio.h>\n\n"' "$sim/serial.log")" -eq 2
grep -q 'PREFIX 40' "$sim/serial.log"

#!/bin/bash
# Exercise the remap in a synthetic job through the live Rust and C code.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
b=build/qwen-goal
a=$b/mirror-test
mkdir -p "$a"
src=$b/mirror/test-tree/ja/sarashina/qpu.h
{
    echo 'typedef unsigned u32; static u32 q_pending,q_error;'
    sed -n '/^static u32 mirror_lane/,/^}/p' "$src"
    echo 'u32 check_lanes(u32 i) {'
    echo 'u32 workers=12, slots=8, m=4608, k=896, n=1, u[3]={0,0,0x40000000u+64*i};'
    sed -n '/^      if(mirror_armed) {/,/^      }/p' "$src"
    echo 'return (u[2]-0x40000000u)/64;}'
} >"$a/map.c"
grep -q 'mirror_lane\[i\]' "$a/map.c"
clang --target=arm-none-eabi -mcpu=arm1176jzf-s -mfpu=vfp -mfloat-abi=hard -O2 -c "$a/map.c" -o "$a/map.o"
bash "$p/bus.sh" mirror
echo 'PASS ARM1176 mirror 768 jobs, all 4608 x 1/2 stripes, bounds, invalid lane, late mismatch'

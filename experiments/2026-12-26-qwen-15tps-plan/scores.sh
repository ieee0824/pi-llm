#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
a=build/qwen-goal/scores-fixture
mkdir -p "$a"
cp ja/sarashina/src/qwen/scores.rs "$a/scores.rs"
cp "$p/scores.rs" "$a/main.rs"
target=armv6-none-eabihf
lib=build/qwen-goal/work/target/$target/release
rlib() {
    local name
    name=$(llvm-ar t "$lib/libsarashina_zero.a" | awk -v want="$1-" '!ok&&index($0,want)==1{ok=1;print}')
    test -n "$name"
    printf '%s/deps/lib%s.rlib' "$lib" "${name%%.*}"
}
clang --target=arm-none-eabi -mcpu=arm1176jzf-s -mfpu=vfp -mfloat-abi=hard -DSARASHINA -c start.S -o "$a/start.o"
rustc +nightly-2026-02-12 --edition 2021 --target "$target" -C target-cpu=arm1176jzf-s \
    -C opt-level=3 -C panic=abort -L dependency="$lib/deps" \
    --cfg 'feature="qwen-ranked"' --cfg 'feature="qwen-bands"' \
    --extern core="$(rlib core)" --extern compiler_builtins="$(rlib compiler_builtins)" \
    -C link-arg=-Tlink.ld -C link-arg=--defsym=__model_start=0x05000000 \
    -C link-arg="$a/start.o" "$a/main.rs" -o "$a/scores.elf"
rc=0
qemu-system-arm -M raspi0 -display none -serial null -monitor none \
    -semihosting-config enable=on,target=native -kernel "$a/scores.elf" || rc=$?
if [[ $rc != 250 ]];then echo "ARM score test failed at $rc" >&2;exit 1;fi
echo 'PASS ARM1176 ranking trials=96 base=6144 prompt=0..4096 moments=480 ids, score bits, sums, peaks, ties, subnormal inputs'

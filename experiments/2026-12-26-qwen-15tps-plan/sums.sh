#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
a=build/qwen-goal/sums-fixture
mkdir -p "$a"
sed -n '/^pub(super) fn squares(x:/,/^}/p; /^pub(super) fn squares_impl</,/^}/p; /^pub(super) fn square_pair</,/^}/p' ja/sarashina/src/qwen/vector.rs > "$a/rows.rs"
test "$(grep -c 'fn square' "$a/rows.rs")" -eq 3
cp "$p/sums.rs" "$a/main.rs"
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
    --extern core="$(rlib core)" --extern compiler_builtins="$(rlib compiler_builtins)" \
    -C link-arg=-Tlink.ld -C link-arg=--defsym=__model_start=0x05000000 \
    -C link-arg="$a/start.o" "$a/main.rs" -o "$a/sums.elf"
rc=0
qemu-system-arm -M raspi0 -display none -serial null -monitor none \
    -semihosting-config enable=on,target=native -kernel "$a/sums.elf" || rc=$?
if [[ $rc != 250 ]];then echo "ARM sum test failed at $rc" >&2;exit 1;fi
echo 'PASS ARM1176 RMS sums 128 trials, two orders, single, paired, zeros, subnormal, mixed, max, FPSCR, guards'

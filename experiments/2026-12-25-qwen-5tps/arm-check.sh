#!/bin/bash
# Run after make qwen-zero with the pinned toolchain. Keep this test
# out of the production image and use the actual assembled result checks.
set -euo pipefail
z=experiments/2026-12-25-qwen-5tps
out=build/qwen-5tps/arm-test
mkdir -p "$out"
target=armv6-none-eabihf
lib=build/qwen/target/$target/release
a=$lib/libsarashina_zero.a
member=$(llvm-ar t "$a" | awk '/^sarashina_zero-.*\.rcgu.o$/{print;exit}')
llvm-ar p "$a" "$member" > "$out/combined.o"
llvm-objcopy --only-section=.text --keep-global-symbol=qw_copy_checked \
    --keep-global-symbol=qw_mul_checked "$out/combined.o" "$out/checked.o"
clang --target=arm-none-eabi -mcpu=arm1176jzf-s -mfpu=vfp -mfloat-abi=hard \
    -DSARASHINA -c start.S -o "$out/start.o"
# Select the rlibs from the same build even if other toolchains have
# populated the target directory.
rlib() {
    local name=$1 object
    object=$(llvm-ar t "$a" | awk -v name="$name-" 'index($0,name)==1 {print; exit}')
    [ -n "$object" ] || return 1
    printf '%s/deps/lib%s.rlib' "$lib" "${object%%.*}"
}
core=$(rlib core)
builtins=$(rlib compiler_builtins)
rustc +nightly-2026-02-12 --edition 2021 --target "$target" -C target-cpu=arm1176jzf-s \
    -C opt-level=3 -C panic=abort --cfg 'feature="qwen"' --cfg 'feature="qwen-fast"' \
    -L dependency="$lib/deps" --extern core="$core" --extern compiler_builtins="$builtins" \
    -C link-arg=-Tlink.ld -C link-arg=--defsym=__model_start=0x05000000 \
    -C link-arg="$out/start.o" -C link-arg="$out/checked.o" "$z/arm-check.rs" -o "$out/check.elf"
rc=0
qemu-system-arm -M raspi0 -display none -serial null -monitor none \
    -semihosting-config enable=on,target=native -kernel "$out/check.elf" || rc=$?
if [ "$rc" -ne 42 ]; then echo "ARM check failed ($rc)" >&2; exit 1; fi
echo "PASS ARM1176 VFP: 16 GQA lengths (1..4096), 7 heads, normalization, residual and gate"
echo "PASS checked output: 192 non-finite injections, finite copy and multiply, FPSCR length/stride"

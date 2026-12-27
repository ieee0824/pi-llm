#!/bin/bash
# This uses the same target, compiler, Rust core and start.S as boundary.sh.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
b=build/qwen-goal
case ${1:-bus} in
    bus) a=$b/bus-test; file=bus; extra=() ;;
    mirror) a=$b/mirror-test; file=mirror-fixture; extra=(-C link-arg="$a/map.o") ;;
    sweep) a=$b/sweep-test; file=sweep-fixture; extra=(-C link-arg="$a/map.o") ;;
    *) exit 2 ;;
esac
mkdir -p "$a"
target=armv6-none-eabihf
lib=$b/work/target/$target/release
rlib() {
    local object
    object=$(llvm-ar t "$lib/libsarashina_zero.a"|awk -v name="$1-" '!matched && index($0,name)==1 {print; matched=1}')
    test -n "$object"
    printf '%s/deps/lib%s.rlib' "$lib" "${object%%.*}"
}
if [[ $file == sweep-fixture ]]; then
    clang --target=arm-none-eabi -mcpu=arm1176jzf-s -mfpu=vfp -mfloat-abi=hard -O2 \
        -c "$p/sweep-fixture.c" -o "$a/map.o"
fi
core=$(rlib core)
builtins=$(rlib compiler_builtins)
clang --target=arm-none-eabi -mcpu=arm1176jzf-s -mfpu=vfp -mfloat-abi=hard -DSARASHINA -c start.S -o "$a/start.o"
rustc +nightly-2026-02-12 --edition 2021 --target "$target" -C target-cpu=arm1176jzf-s \
    -C opt-level=3 -C panic=abort -L dependency="$lib/deps" \
    --extern core="$core" --extern compiler_builtins="$builtins" \
    -C link-arg=-Tlink.ld -C link-arg=--defsym=__model_start=0x05000000 \
    -C link-arg="$a/start.o" ${extra[@]+"${extra[@]}"} "$p/$file.rs" -o "$a/test.elf"
rc=0
qemu-system-arm -M raspi0 -display none -serial null -monitor none \
    -semihosting-config enable=on,target=native -kernel "$a/test.elf" || rc=$?
if [[ $rc != 250 ]]; then echo "$file fixture failure status=$rc" >&2; exit 1; fi
if [[ $file == mirror-fixture ]]; then exit 0; fi
if [[ $file == sweep-fixture ]]; then
    echo "PASS ARM1176 sweep 6 strides, 12 workers, 16 lanes, 3360 requests, bounds, invalid stride, last lane"
    exit 0
fi
code() {
    llvm-objdump --disassemble-symbols=qw_read_lines "$1" | awk '/^[[:space:]]*[0-9a-f]+:/ {print $2}'
}
code "$a/test.elf" >"$a/test.words"
code "$b/bus/kernel.elf" >"$a/live.words"
test "$(wc -l <"$a/test.words")" -eq 12
cmp "$a/live.words" "$a/test.words"
echo 'PASS ARM1176 bus 12 opcodes, read checksums, width 1/2 rotation, counter mapping, invalid jobs, reset'

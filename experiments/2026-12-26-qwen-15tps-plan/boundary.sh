#!/bin/bash
# ARM-only fixtures compile real speculation logic, no real USB or SD.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
b=build/qwen-goal
a=$b/boundary
src=ja/sarashina/src
mkdir -p "$a/net"
cp "$p/boundary.rs" "$a/"
cp "$src"/qwen/{guide,penalty,priced,route,twin}.rs "$a/net/"
sed -n '/^fn is_eos(/,/^}/p' "$src/usb.rs" > "$a/net/eos.rs"
grep -q 'fn is_eos' "$a/net/eos.rs"
export SARA_ASSETS="$PWD/$b/work/assets"
target=armv6-none-eabihf
lib=$b/work/target/$target/release
rlib() {
    local object
    object=$(llvm-ar t "$lib/libsarashina_zero.a"|awk -v name="$1-" '!matched && index($0,name)==1 {print; matched=1}')
    test -n "$object"
    printf '%s/deps/lib%s.rlib' "$lib" "${object%%.*}"
}
core=$(rlib core)
builtins=$(rlib compiler_builtins)
clang --target=arm-none-eabi -mcpu=arm1176jzf-s -mfpu=vfp -mfloat-abi=hard -DSARASHINA -c start.S -o "$a/start.o"
for v in base skip next wide price mask; do
    cfg=()
    for feat in qwen qwen-join qwen-hot qwen-penalty qwen-guide qwen-route qwen-cap512; do cfg+=(--cfg "feature=\"$feat\"");done
    case "$v" in
        base) ;;
        mask) cfg+=(--cfg 'feature="qwen-mask-overlap"') ;;
        wide) cfg+=(--cfg 'feature="qwen-route-price"' --cfg 'feature="qwen-route-wide"') ;;
        *) cfg+=(--cfg "feature=\"qwen-route-$v\"") ;;
    esac
    rustc +nightly-2026-02-12 --edition 2021 --target "$target" -C target-cpu=arm1176jzf-s \
        -C opt-level=3 -C panic=abort "${cfg[@]}" -L dependency="$lib/deps" \
        --extern core="$core" --extern compiler_builtins="$builtins" \
        -C link-arg=-Tlink.ld -C link-arg=--defsym=__model_start=0x05000000 \
        -C link-arg="$a/start.o" "$a/boundary.rs" -o "$a/$v.elf"
    rc=0
    qemu-system-arm -M raspi0 -display none -serial null -monitor none \
        -semihosting-config enable=on,target=native -kernel "$a/$v.elf" || rc=$?
    if [[ $rc != 250 ]]; then echo "$v fixture failure status=$rc" >&2; exit 1; fi
    echo "PASS $v scalar/paired A/D accepted, rejected, cutoff, CTX 4095/4096, EOS, cancellation, restart"
done

#!/bin/bash
# Run after build.sh stage192. Mock the doorbell and wait only. No MMIO,
# USB, SD, Rust inference stub, or MAC timing is involved.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-25-qwen-ffn-redesign
b=build/qwen-ffn-redesign
j=ja/sarashina
a=$b/dispatch
mkdir -p "$a"
[[ -f $b/inputs.bin ]] || bash "$p/inputs.sh"
test "$(wc -c < "$b/inputs.bin")" -eq 1277952
cp "$p/round_test.go" "$a/round_test.go"
FFN_RTZ=yes go test -buildvcs=false -count=1 "$a/round_test.go"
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
arm=(--target=arm-none-eabi -mcpu=arm1176jzf-s -mfpu=vfp -mfloat-abi=hard)
clang "${arm[@]}" -DSARASHINA -c start.S -o "$a/start.o"
# Take the production driver's actual includes and all descriptor checks.
sed '/^#ifdef SARA_QPU/,$d' "$j/hal.c" > "$a/captured.h"
echo 'static void capture(const u32 *,u32); static u32 packs,overlap;' >> "$a/captured.h"
sed '/^static void q_start(const u32 \*code, u32 workers) {/a\
  capture(code,workers); return;
/^u32 hal_q_wait(void) {/a\
  q_pending=0; return q_error;
/^static void q_row_prepare(.*) {/a\
  packs++; overlap+=!!q_pending;
' "$j/qpu.h" >> "$a/captured.h"
test "$(grep -c 'capture(code,workers)' "$a/captured.h")" -eq 1
defs=(-DQWEN -DQWEN_BURST -DQWEN_CROSS -DQWEN_FAST -DQWEN_FLOW -DQWEN_FOUR -DQWEN_HI
      -DQWEN_ISSUE=2 -DQWEN_LOOP -DQWEN_MAP -DQWEN_ONLINE -DQWEN_PIPE -DQWEN_PLANE
      -DQWEN_RANK -DQWEN_READ=2 -DQWEN_RESCUE -DQWEN_SETUP=3 -DQWEN_SHARE_KV
      -DQWEN_SIX -DQWEN_STREAM -DQWEN_TRIO -DQWEN_WIDE -DSARASHINA -DSARA_DEV
      -DSARA_INPUT_REUSE -DSARA_QPU -DSARA_PITCH -DSARA_EP0 -DSARA_DIRECT
      -DSARA_PAIR_Q4 -DSARA_QUAD_Q4 -DSARA_QUAD_MIN=9 -DSARA_TMU_AHEAD)
test "$(grep -c 'packs++; overlap' "$a/captured.h")" -eq 1
variants=( row1 row2 row3 line run row192 stage stage192 hoist even ring6 ring8 mixed byte ahead edge-mixed edge-byte edge-ahead edge-tile edge-roll edge-oct edge-up-oct edge-linear fuse2 sync-fuse2 fuse3 fold1 fold2 fold3 penta1 penta2 penta3 braid2 braid3 warm2 octave2 span2 span-suf3 spill2 spillwide2 octave-suf3 suf1 suf2 suf3 )
if (( $# )); then
    for test_variant in "$@"; do
        [[ " ${variants[*]} " == *" $test_variant "* ]] || { echo "unknown variant $test_variant" >&2; exit 2; }
    done
    variants=("$@")
fi
for variant in "${variants[@]}"; do
    mask=3
    opt=(-DQWEN_RUN)
    extra=(--cfg 'feature="qwen-row"')
    loader=()
    case "$variant" in
        row[123]) mask=${variant#row}; opt=(-UQWEN_LINE) ;;
        line) opt=(-DQWEN_LINE) ;;
        fuse[123]|fold[123]|sync-fuse[123]|sync-fold[123]|penta[123]|braid[123]|warm2|octave2)
            scheme=${variant#sync-}
            mask=${scheme: -1}
            opt=("-DQWEN_LATCH_${scheme%?}" -DQWEN_EDGE2)
            if [[ $scheme == "$variant" && $scheme != penta* ]]; then opt+=(-DQWEN_ROW_STAGE); fi ;;
        spill2|spillwide2)
            mask=2
            opt=(-DQWEN_LATCH_octave -DQWEN_EDGE2 -DQWEN_ROW_STAGE -DQWEN_SPILL)
            if [[ $variant == spillwide2 ]]; then opt+=(-DQWEN_SPILL8); fi
            extra+=(--cfg 'feature="qwen-row-spill"')
            [[ -f "$b/spill.bin" ]] || FFN_SPILL=yes FFN_RTZ=yes FFN_SPILL_VECTORS="$PWD/$b/spill.bin" bash "$p/replay.sh" --full
            echo "9a55e092c0b97bc9000bb91db89e635782b80b50455edd704c53df2fa28f2eff  $b/spill.bin" | shasum -a 256 -c -
            loader=(-device "loader,file=$b/spill.bin,addr=0x08400000,force-raw=on") ;;
        span2|span-suf3)
            mask=2
            opt=(-DQWEN_LATCH_octave -DQWEN_EDGE2 -DQWEN_ROW_STAGE -DQWEN_ROW_WIDE)
            if [[ $variant == span-suf3 ]]; then opt+=(-DQWEN_SUFFIX_READ=3); fi ;;
        octave-suf3)
            mask=2
            opt=(-DQWEN_LATCH_octave -DQWEN_EDGE2 -DQWEN_ROW_STAGE -DQWEN_SUFFIX_READ=3) ;;
        suf[123])
            mask=2
            opt=(-DQWEN_LATCH_fold -DQWEN_EDGE2 -DQWEN_ROW_STAGE "-DQWEN_SUFFIX_READ=${variant:3:1}") ;;
        row192|stage192) opt+=(-DQWEN_ROW192) ;;
        edge-up-*) opt+=(-DQWEN_ROW192 -DQWEN_ROW_STAGE "-DQWEN_FETCH_${variant#edge-up-}" -DQWEN_EDGE2 -DQWEN_ROW_UP) ;;
        edge-*) opt+=(-DQWEN_ROW192 -DQWEN_ROW_STAGE "-DQWEN_FETCH_${variant#edge-}" -DQWEN_EDGE2) ;;
        hoist|even|ring6|ring8|mixed|byte|ahead|tile|roll|oct) opt+=(-DQWEN_ROW192 -DQWEN_ROW_STAGE "-DQWEN_FETCH_$variant") ;;
    esac
    if [[ "$variant" == stage* ]]; then opt+=(-DQWEN_ROW_STAGE); fi
    clang "${arm[@]}" "${defs[@]}" "${opt[@]}" -DQWEN_ROW="$mask" -I"$j" -I"$a" -ffunction-sections -fdata-sections \
        -O3 -ffreestanding -Wall -Wextra -Werror -Wno-unused-function -c "$p/dispatch.c" -o "$a/submit.o"
    rustc +nightly-2026-02-12 --edition 2021 --target "$target" -C target-cpu=arm1176jzf-s \
        -C opt-level=3 -C panic=abort "${extra[@]}" --cfg 'feature="qwen-plane"' \
        -L dependency="$lib/deps" --extern core="$core" --extern compiler_builtins="$builtins" \
        -C link-arg=-Tlink.ld -C link-arg=--defsym=__model_start=0x05000000 \
        -C link-arg="$a/start.o" -C link-arg="$a/submit.o" "$p/dispatch.rs" -o "$a/$variant.elf"
    rc=0
    qemu-system-arm -M raspi0 -display none -serial null -monitor none ${loader[@]+"${loader[@]}"} \
        -device "loader,file=$b/inputs.bin,addr=0x08000000,force-raw=on" \
        -device "loader,file=$a/correction.bin,addr=0x08200000,force-raw=on" \
        -semihosting-config enable=on,target=native -kernel "$a/$variant.elf" || rc=$?
    if [[ $rc != 250 ]]; then echo "dispatch failure variant=$variant line/status=$rc" >&2; exit 1; fi
    echo "PASS ARM1176 variant=$variant layers=24 widths=1,2 invalid=3"
done

# Test the production Rust scheduler separately. Give the private build a
# device-ready fixture and inspect the latched error. No production flags
# or device admission checks on a real Pi are changed.
mkdir -p "$a/qwen"
cp "$j/src/qwen/"{accel.rs,center.rs,ff.rs,row.S,spill.S} "$a/qwen/"
cp "$j/src/q4_cpu.S" "$a/"
echo 'pub fn test_device(init:bool)->u32 {unsafe{if init {VERIFIED=true} FAULT}}' >> "$a/qwen/accel.rs"
export SARA_ASSETS="$PWD/$b/work/assets"
flags=(--cfg 'feature="qwen"')
for flag in shared wide plane cross overlap-ff vgate early-mul fast row row-stage; do
    flags+=(--cfg "feature=\"qwen-$flag\"")
done
for mode in stage stage192 spill2; do
    mode_flags=("${flags[@]}")
    if [[ $mode == stage192 ]]; then mode_flags+=(--cfg 'feature="qwen-row192"'); fi
    errors=128
    if [[ $mode == spill2 ]]; then mode_flags+=(--cfg 'feature="qwen-row-spill"'); errors=129; fi
    rustc +nightly-2026-02-12 --edition 2021 --target "$target" -C target-cpu=arm1176jzf-s \
        -C opt-level=3 -C panic=abort "${mode_flags[@]}" -L dependency="$lib/deps" \
        --extern core="$core" --extern compiler_builtins="$builtins" -C link-arg=-Tlink.ld \
        -C link-arg=--defsym=__model_start=0x05000000 -C link-arg="$a/start.o" \
        "$p/stage.rs" -o "$a/rust-$mode.elf"
    rc=0
    qemu-system-arm -M raspi0 -display none -serial null -monitor none \
        -semihosting-config enable=on,target=native -kernel "$a/rust-$mode.elf" || rc=$?
    if [[ $rc != 254 ]]; then echo "Rust $mode line/status=$rc" >&2; exit 1; fi
    echo "PASS ARM1176 Rust $mode calls=16 cancellations=32 errors=$errors"
done

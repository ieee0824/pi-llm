#!/bin/bash
# After build.sh pack-vfp. Use the same Rust core, builtins and boot code.
set -euo pipefail
cd "$(dirname "$0")/../.."
exp=experiments/2026-12-25-qwen-15tps
out=build/qwen-15tps/arm-test
mkdir -p "$out"
target=armv6-none-eabihf
lib=build/qwen-15tps/work/target/$target/release
a=$lib/libsarashina_zero.a
rlib() {
    local object
    object=$(llvm-ar t "$a"|awk -v name="$1-" '!matched && index($0,name)==1 {print; matched=1}')
    test -n "$object"
    printf '%s/deps/lib%s.rlib' "$lib" "${object%%.*}"
}
core=$(rlib core)
builtins=$(rlib compiler_builtins)
clang --target=arm-none-eabi -mcpu=arm1176jzf-s -mfpu=vfp -mfloat-abi=hard \
    -DSARASHINA -c start.S -o "$out/start.o"
args=()
program=arm-check
flags=(--cfg 'feature="qwen-pack-vfp"' --cfg 'feature="qwen-short"')
check() {
rustc +nightly-2026-02-12 --edition 2021 --target "$target" -C target-cpu=arm1176jzf-s "$@" \
    -C opt-level=3 -C panic=abort --cfg 'feature="qwen-fast"' --cfg 'feature="qwen"' \
    "${flags[@]}" \
    -L dependency="$lib/deps" --extern core="$core" --extern compiler_builtins="$builtins" \
    -C link-arg=-Tlink.ld -C link-arg=--defsym=__model_start=0x05000000 \
    -C link-arg="$out/start.o" "$exp/$program.rs" -o "$out/check.elf"
rc=0
qemu-system-arm "${args[@]}" -M raspi0 -display none -serial null -monitor none \
    -semihosting-config enable=on,target=native -kernel "$out/check.elf" || rc=$?
if [ "$rc" -ne 42 ]; then echo "ARM check failed ($rc)" >&2; exit 1; fi
if [[ $program = arm-check ]]; then
    echo 'PASS ARM1176: 7 input ranges, packed vectors / bias / scales, invalid values, VFP three-way sum, bounds, FPSCR'
fi
}
if [[ $# -eq 1 && $1 = --ff-replay ]]; then
    bash "$exp/act.sh" --gate-data
    program=ff-replay
    export SARA_ASSETS="$PWD/build/qwen-15tps/work/assets"
    args=(-device "loader,file=$out/gate.bin,addr=0x08000000,force-raw=on")
    flags=()
    for flag in shared wide plane cross overlap-ff vgate early-mul; do
        flags+=(--cfg "feature=\"qwen-$flag\"")
    done
    for mode in read2 gate-run gate-bank zip; do
        opts=()
        case "$mode" in
            gate-run) opts+=(--cfg 'feature="qwen-gate-run"') ;;
            gate-bank) opts+=(--cfg 'feature="qwen-gate-run"' --cfg 'feature="qwen-ping"' --cfg 'feature="qwen-stage-ff"') ;;
            zip) opts+=(--cfg 'feature="qwen-zip"') ;;
        esac
        check "${opts[@]}"
        echo "PASS ARM $mode: 720 singles, 360 pairs, 20 errors, 6 cancellations (replayed HAL, no GPU)"
    done
    exit 0
fi
if [[ $# -eq 1 && ( $1 = --gate || $1 = --gate-replay ) ]]; then
    args=(-icount shift=4,align=off,sleep=off)
    export QW_COPY="$PWD/$out/checked-copy.S"
    # Reuse the actual checked copy instead of timing a simplified loop.
    sed -n '/    \.global qw_copy_checked/,/    \.size qw_copy_checked/p' ja/sarashina/src/qwen/accel.rs > "$QW_COPY"
    opts=(--cfg 'feature="qwen-vgate"' --cfg 'feature="qwen-gate-run"' --cfg gate_test)
    if [[ $1 = --gate-replay ]]; then
        bash "$exp/act.sh" --gate-data
        export QW_MUL="$PWD/$out/checked-mul.S"
        sed -n '/    \.global qw_mul_checked/,/    \.size qw_mul_checked/p' ja/sarashina/src/qwen/accel.rs > "$QW_MUL"
        args+=(-device "loader,file=$out/gate.bin,addr=0x08000000,force-raw=on")
        opts+=(--cfg gate_replay)
    fi
    check "${opts[@]}" 2>&1 | tee "$out/gate.txt"
    awk '
        /^[0-9]+$/ {
            j=(n++ % 10)
            if (!j) {
                size=$1+0
                if (size != (n==1 ? 4608 : 9216)) exit 1
                next
            }
            slot=(j-1)%3
            if ($1+0<=0) exit 1
            if (j<=3 || $1+0<lo[slot]) lo[slot]=$1+0
            if (j<=3 || $1+0>hi[slot]) hi[slot]=$1+0
            if (j==9) {
                printf "values=%d repeats=3 virtual_us",size
                for (k=0;k<3;k++) printf " U%d=%d..%d",k,lo[k],hi[k]
                printf "\n"
            }
        }
        END {if (n!=20) exit 1}
    ' "$out/gate.txt"
    echo 'PASS ARM1176 exact SiLU blocks, boundaries, checked copy, FPSCR'
    if [[ $1 = --gate-replay ]]; then echo 'PASS QW41 SiLU and multiply, 3502080 values per variant, sentinels and invalid lanes'; fi
    exit 0
fi
if [[ $# != 0 ]]; then echo "usage: $0 [--gate|--gate-replay|--ff-replay]" >&2; exit 2; fi
check
check --cfg 'feature="qwen-signed"'
check --cfg 'feature="qwen-signed"' --cfg 'feature="qwen-limit"'
check --cfg 'feature="qwen-signed"' --cfg 'feature="qwen-l1"'
check --cfg 'feature="qwen-low"'
check --cfg rail
echo "PASS ARM1176 three-position input: P,Q,bias,scales,limits,invalid inputs,FPSCR"

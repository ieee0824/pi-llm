#!/bin/bash
# Exercise the same wide-panel control paths as the device with the
# earlier, validated 720-row gate/up data. Modelled HAL, no device.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-25-qwen-15tps
b=build/qwen-goal
a=$b/bank-check
names=(bank1 bank2 banks)
if [[ ${1:-} == --hints ]]; then
    a=$b/touch-check
    names=(touch32 touch64 early32 early64 early96 early128)
fi
if [[ ${1:-} == --peel ]];then
    a=$b/peel-check
    names=(peelcopy peellong peel)
fi
if [[ ${1:-} == --cascade ]];then
    a=$b/cascade-check
    names=(cascade overfeed)
fi
if [[ ${1:-} == --panel ]];then
    a=$b/panel-check
    names=(panel256 panelreg)
fi
if [[ ${1:-} == --residual ]];then
    a=$b/residual-check
    names=(addo adddown addboth addnear)
fi
if [[ ${1:-} == --transfer ]];then
    a=$b/transfer-check
    names=(adddirect addturn addcopy)
fi
if [[ ${1:-} == --rotary ]];then
    a=$b/rotary-check
    names=(angles heads scatter turnmix)
fi
input=build/qwen-15tps/arm-test/gate.bin
mkdir -p "$a"
[[ -f "$input" ]] || bash "$p/act.sh" --gate-data
test "$(wc -c <"$input")" -eq 28016648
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
# This fixture was originally written for the 768-row input panel.
sed -e 's|../../ja/|../../../ja/|g' \
    -e 's/^const STAGED:.*/fn staged() -> bool { unsafe { (DEVICE.rows==1 \&\& cfg!(feature="qwen-receive-single")) || (DEVICE.rows==2 \&\& cfg!(feature="qwen-receive-pair")) } }/' \
    -e 's/STAGED/staged()/g' -e 's/j\[14\] == 4/j[14] == 8/' \
    -e 's/if staged() {/if !staged() { assert_eq!(*jobs.add(15), 0); } else {/' \
    "$p/ff-replay.rs" > "$a/replay.rs"
grep -q 'j\[14\] == 8' "$a/replay.rs"
if [[ ${1:-} == --residual || ${1:-} == --transfer ]];then
    input=build/qwen-ffn-redesign/inputs.bin
    test "$(wc -c < "$input")" -eq 1277952
    sed -e 's|^#\[path = "|#[path = "../../../ja/sarashina/src/qwen/|' \
        -e 's|include_str!("\.\./|include_str!("../../../ja/sarashina/src/|g' \
        ja/sarashina/src/qwen/accel.rs > "$a/accel.rs"
    echo "pub fn reset_test_gpu(){unsafe{VERIFIED=true;}begin(b'Y').unwrap()}" >> "$a/accel.rs"
    if [[ ${1:-} == --transfer ]];then
        echo 'pub fn check_copy(m:Matrix, x:&[f32], y:&mut[f32], fed:bool){m.down_reuse(x,y,fed).unwrap()}' >> "$a/accel.rs"
    fi
    cp "$(dirname "$0")/residual.rs" "$a/residual.rs"
fi
if [[ ${1:-} == --rotary ]];then
    mkdir -p "$a/src"
    cp -R ja/sarashina/src/. "$a/src/"
    cat "$(dirname "$0")/rotary.rs" >> "$a/src/qwen/online.rs"
    cp "$(dirname "$0")/rotary-root.rs" "$a/rotary.rs"
fi
for name in "${names[@]}"; do
    source="$a/replay.rs"
    if [[ $name == early* || $name == touch* ]];then
        # Use the same paths as the actual kernel, not the unedited source.
        dst=$(cat "$b/$name/srcdir.txt")
        test "$dst" = "$b/$name/test-tree/ja/sarashina"
        source="$a/$name.rs"
        sed "s|../../../ja/sarashina/|../$name/test-tree/ja/sarashina/|g" "$a/replay.rs" > "$source"
        grep -Fq "../$name/test-tree/ja/sarashina/src/qwen/net.rs" "$source"
        llvm-objdump -d --disassemble-symbols=qw_gate_run "$b/$name/kernel.elf" > "$a/$name.txt"
        actual=$(awk '$3=="pld" {print $2}' "$a/$name.txt")
        test "$actual" = "$(printf 'f5d0f%03x' "${name:5}")"
        echo "$name PLD [$actual]"
    fi
    flags=()
    for flag in shared wide plane cross overlap-ff vgate early-mul gate-run row-wide; do
        flags+=(--cfg "feature=\"qwen-$flag\"")
    done
    expected=42
    if [[ ${1:-} == --rotary ]];then
        expected=253
        source=$a/rotary.rs
        flags+=(--cfg 'feature="qwen-online"' --cfg 'feature="qwen-turn"')
        for mode in angles heads scatter;do
            if [[ $name == $mode || $name == turnmix ]];then flags+=(--cfg "feature=\"qwen-$mode\"");fi
        done
    elif [[ $name == add* ]];then
        expected=253
        source=$a/residual.rs
        flags+=(--cfg 'feature="qwen-plane-o"' --cfg 'feature="qwen-row-stage"')
        if [[ $name != adddown && $name != addcopy ]];then flags+=(--cfg 'feature="qwen-add-o"');fi
        if [[ $name != addo ]];then flags+=(--cfg 'feature="qwen-add-down"');fi
        if [[ $name == addnear ]];then flags+=(--cfg 'feature="qwen-add-near"');fi
        if [[ ${1:-} == --transfer ]];then
            for flag in prefix solo feed feed-tile borrow-one ping bounded;do flags+=(--cfg "feature=\"qwen-$flag\"");done
            if [[ $name != addturn ]];then flags+=(--cfg 'feature="qwen-direct-o"');fi
        fi
    elif [[ $name == touch* ]]; then
        # With qwen-ping disabled a descriptor has only 15 words.
        sed '/if !staged() { assert_eq!(\*jobs.add(15)/,+2d' "$source" > "$a/regular.rs"
        source="$a/regular.rs"
        ! grep -Fq 'jobs.add(15)' "$source"
    else
        flags+=(--cfg 'feature="qwen-stage-ff"' --cfg 'feature="qwen-ping"')
    fi
    if [[ ${1:-} == --cascade || ${1:-} == --panel ]];then
        source="$(dirname "$0")/peel.rs"
        flags+=(--cfg 'feature="qwen-peel"' --cfg 'feature="qwen-cascade"' --cfg 'feature="qwen-row-stage"')
        if [[ $name != cascade ]];then flags+=(--cfg 'feature="qwen-feed"' --cfg 'feature="qwen-feed-tile"');fi
        if [[ $name == panelreg ]];then flags+=(--cfg 'feature="qwen-panel-reg"');fi
        if [[ $name == panel256 ]];then flags+=(--cfg 'feature="qwen-panel-256"');fi
    elif [[ $name == peel* ]];then
        source="$(dirname "$0")/peel.rs"
        flags+=(--cfg 'feature="qwen-peel"')
        if [[ $name != peel ]];then flags+=(--cfg 'feature="qwen-peel-copy"');fi
        if [[ $name == peellong ]];then flags+=(--cfg 'feature="qwen-peel-long"');fi
    elif [[ $name != add* && ${1:-} != --rotary ]];then
        if [[ $name != bank2 && $name != touch* ]]; then flags+=(--cfg 'feature="qwen-receive-single"'); fi
        if [[ $name != bank1 && $name != touch* ]]; then flags+=(--cfg 'feature="qwen-receive-pair"'); fi
    fi
    rustc +nightly-2026-02-12 --edition 2021 --target "$target" -C target-cpu=arm1176jzf-s \
        -C opt-level=3 -C panic=abort --cfg 'feature="qwen-fast"' --cfg 'feature="qwen"' \
        "${flags[@]}" -L dependency="$lib/deps" --extern core="$core" --extern compiler_builtins="$builtins" \
        -C link-arg=-Tlink.ld -C link-arg=--defsym=__model_start=0x05000000 \
        -C link-arg="$a/start.o" "$source" -o "$a/$name.elf"
    rc=0
    qemu-system-arm -M raspi0 -display none -serial null -monitor none \
        -device "loader,file=$input,addr=0x08000000,force-raw=on" \
        -semihosting-config enable=on,target=native -kernel "$a/$name.elf" || rc=$?
    if [[ $rc != "$expected" ]]; then echo "ARM failure $name rc=$rc" >&2;exit 1;fi
    if [[ ${1:-} == --rotary ]];then
        echo "PASS $name all 4096 positions x 1152 words, FPSCR, 32/64/896/1792 scatter, 2784 nonfinite, guards"
    elif [[ ${1:-} == --transfer ]];then
        echo "PASS $name ARM1176 24 layers, O and down, solo and both pair layouts, feed reuse, copy, add, guards, errors, cancellations"
    elif [[ $name == add* ]];then
        echo "PASS $name 24 layers x O/down x single/pair, lengths 8..896, 192 nonfinite, guards, inactive paths, errors, cancellations"
    elif [[ ${1:-} == --cascade || ${1:-} == --panel ]];then
        errors=36
        if [[ $name != cascade ]];then errors=38;fi
        echo "PASS $name four panels 720 singles, 360 pairs, $errors errors, 12 cancellations"
    elif [[ $name == peel* ]];then
        echo "PASS $name gate panels 720 singles, 360 pairs, 28 errors, 8 cancellations"
    else
        echo "PASS $name wide gate 720 singles, 360 pairs, 20 errors, 6 cancellations"
    fi
done

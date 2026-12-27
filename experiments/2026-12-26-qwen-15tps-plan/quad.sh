#!/bin/bash
# Compare both ARM kernels to the original implementation in the same
# machine-code test, then extract the exact instructions from each RAM image.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
d=experiments/2026-12-26-ffn-arm
b=build/qwen-goal
a="$b/quad-arm"
mkdir -p "$a"
data=build/qwen-ffn-redesign/inputs.bin
echo "0ab20e957318ac1413258ed8e99dbcaedbafc715401e51c3fb045caef666f8c6  $data" | shasum -a 256 -c -
flags=(--target=arm-none-eabi -mcpu=arm1176jzf-s -mfpu=vfp -mfloat-abi=hard)
clang "${flags[@]}" -DSARASHINA -c start.S -o "$a/start.o"
for name in base four paired; do
    if [[ $name == base ]];then
        { echo '.syntax unified
.arm
.fpu vfp
.text'; cat "$d/original.S"; } > "$a/base.S"
    else
        pair=0; if [[ $name == paired ]];then pair=1;fi
        { echo ".set PAIR_WRITES,$pair";cat "$p/quad.S"; } > "$a/$name.S"
    fi
    clang "${flags[@]}" -c "$a/$name.S" -o "$a/input.o"
    llvm-objcopy --redefine-sym "qw_mul_checked=$name" "$a/input.o" "$a/$name.o"
    llvm-objcopy -O binary -j .text "$a/$name.o" "$a/$name.bin"
done
sed 's/f\[3\]={four,move,paired}/f[2]={four,paired}/; s/j<3;j++/j<2;j++/' "$d/check.c" > "$a/check.c"
grep -q 'f\[2\]={four,paired}' "$a/check.c"
grep -q 'j<2;j++' "$a/check.c"
clang "${flags[@]}" -O2 -ffreestanding -c "$a/check.c" -o "$a/check.o"
lld=$(command -v ld.lld || echo /opt/homebrew/opt/lld@20/bin/ld.lld)
"$lld" -T link.ld --defsym=__model_start=0x05000000 "$a"/{start,base,four,paired,check}.o -o "$a/test.elf"
rc=0
qemu-system-arm -M raspi0 -display none -serial null -monitor none \
    -semihosting-config enable=on,target=native -kernel "$a/test.elf" \
    -device loader,file="$data",addr=0x08000000,force-raw=on || rc=$?
[[ $rc == 250 ]] || { echo "check.c line $rc" >&2; exit 1; }
echo "PASS base/four/paired 24 layers x2 positions x2 tiles, 608 lengths, 1024 errors, bits, guards, input, FPSCR"
for v in "$@";do
    case $v in
        old|leadback|shortback|mix5) name=base ;;
        four) name=four ;;
        paired|unrolled|shortmix) name=paired ;;
        *) exit 2 ;;
    esac
    elf="$b/$v/kernel.elf"
    read -r offset bytes < <(llvm-nm --print-size "$elf" | awk '$4=="qw_mul_checked"{print "0x"$1,"0x"$2}')
    [[ $((offset)) -ge 32768 && $((bytes)) -eq $(wc -c <"$a/$name.bin") ]]
    dd if="$b/$v/boot/kernel.img" bs=1 skip=$((offset-32768)) count=$((bytes)) 2>/dev/null | cmp - "$a/$name.bin"
    echo "PASS $v embedded $name $((bytes)) bytes"
done

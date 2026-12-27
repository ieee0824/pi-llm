#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
a=$(mktemp -d ./run.XXXXXX)
trap 'rm -f "$a"/{kernel.S,kernel.o,kernel.bin,test.bin,all.S,test.o,start.o,check.o,code.txt,test.elf}; rmdir "$a"' EXIT
data=../../build/qwen-ffn-redesign/inputs.bin
echo "0ab20e957318ac1413258ed8e99dbcaedbafc715401e51c3fb045caef666f8c6  $data" | shasum -a 256 -c -
python3 make.py > "$a/all.S"
flags=(--target=arm-none-eabi -mcpu=arm1176jzf-s -mfpu=vfp -mfloat-abi=hard)
clang "${flags[@]}" -DSARASHINA -c ../../start.S -o "$a/start.o"
clang "${flags[@]}" -c "$a/all.S" -o "$a/test.o"
llvm-objcopy -O binary -j .text "$a/test.o" "$a/test.bin"
for name in four paired; do
    {
        printf '.syntax unified\n.arm\n.fpu vfp\n.text\n'
        python3 candidate.py "$name" ../../ja/sarashina/src/qwen/accel.rs |
            sed -n '/^    \.global qw_mul_checked$/,/^    \.size qw_mul_checked,/p' |
            sed 's/{{/{/g;s/}}/}/g;s/{early}/1/g'
    } > "$a/kernel.S"
    clang "${flags[@]}" -c "$a/kernel.S" -o "$a/kernel.o"
    llvm-objcopy -O binary -j .text "$a/kernel.o" "$a/kernel.bin"
    python3 - "$a" "$name" <<'PYTHON'
from pathlib import Path
import sys
p=Path(sys.argv[1])
binary=(p/"kernel.bin").read_bytes()
assert binary and (p/"test.bin").read_bytes().count(binary) == 1
print("PASS candidate",sys.argv[2],len(binary),"bytes")
PYTHON
done
clang "${flags[@]}" -O2 -ffreestanding -c check.c -o "$a/check.o"
lld=$(command -v ld.lld || echo /opt/homebrew/opt/lld@20/bin/ld.lld)
"$lld" -T ../../link.ld --defsym=__model_start=0x05000000 "$a"/{start.o,test.o,check.o} -o "$a/test.elf"
rc=0
qemu-system-arm -M raspi0 -display none -serial null -monitor none \
    -semihosting-config enable=on,target=native -kernel "$a/test.elf" \
    -device loader,file="$data",addr=0x08000000,force-raw=on || rc=$?
[[ $rc == 250 ]] || { echo "failed check.c line $rc"; exit 1; }
echo "PASS base/four/move/paired 24 layers x2 positions x2 tiles, 608 lengths, 1024 errors, bits, guards, input, FPSCR"
llvm-objdump -d "$a/test.o" > "$a/code.txt"
python3 counts.py "$a/code.txt"

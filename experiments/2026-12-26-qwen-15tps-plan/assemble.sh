#!/bin/bash
# Reassemble without replacing any reference bytes in the source tree.
set -euo pipefail
cd "$(dirname "$0")/../.."
assembler=${VC4ASM_DIR:-build/qwen-5tps/vc4asm}
bash experiments/2026-12-25-qwen-15tps/verify-asm.sh
dir=build/qwen-goal/verify
mkdir -p "$dir"
count=0
for src in ja/sarashina/qwenattn*.qasm; do
    ref=${src%.qasm}.inc
    out=$dir/${ref##*/}
    "$assembler/vc4asm" -V -C "$out" "$assembler/share/vc4inc/vc4.qinc" "$src"
    cmp "$out" "$ref"
    ((count+=1))
done
echo "$count attention images match"

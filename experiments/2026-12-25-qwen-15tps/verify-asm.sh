#!/bin/bash
# Compare binaries for every affected entry point, including old experiments.
set -euo pipefail
cd "$(dirname "$0")/../.."
assembler=${VC4ASM_DIR:-build/qwen-5tps/vc4asm}
dir=build/qwen-15tps/verify
mkdir -p "$dir"
count=0
for src in ja/sarashina/gemv4qwen*.qasm; do
    image=${src%.qasm}.inc
    if [[ ! -f $image ]]; then
        case "${src##*/}" in gemv4qwenplane.qasm|gemv4qwenprefill.qasm) continue ;; esac
        echo "missing $image" >&2; exit 1
    fi
    out=$dir/${image##*/}
    "$assembler/vc4asm" -V -C "$out" "$assembler/share/vc4inc/vc4.qinc" "$src"
    cmp "$out" "$image"
    ((count+=1))
done
echo "$count QPU images match"

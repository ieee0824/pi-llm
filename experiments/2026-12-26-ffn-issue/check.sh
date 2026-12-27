#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
d=experiments/2026-12-26-ffn-issue
prev=experiments/2026-12-25-qwen-ffn-redesign
plan=experiments/2026-12-26-qwen-15tps-plan
asm=${VC4ASM_DIR:-build/qwen-5tps/vc4asm}
src=ja/sarashina
tmp=$(mktemp -d "$d/.replay.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
cp "$src"/{gemv4qwenspan2.qasm,qwenfuse.qinc,gemv4qwenplane.qasm} "$tmp/"
assemble() {
   "$asm/vc4asm" -V -C "$tmp/$1.inc" "$asm/share/vc4inc/vc4.qinc" "$tmp/gemv4qwenspan2.qasm"
}
assemble gemv4qwenspan2
cmp "$tmp/gemv4qwenspan2.inc" "$src/gemv4qwenspan2.inc"
patch -s "$tmp/gemv4qwenplane.qasm" < "$d/span2.patch"
{ echo '.set SHORT_BACK, 1'; cat "$src/gemv4qwenspan2.qasm"; } > "$tmp/gemv4qwenspan2.qasm"
assemble gemv4qwenshortback
shasum -a 256 "$tmp"/*.inc
cmp "$tmp/gemv4qwenshortback.inc" "$d/gemv4qwenshortback.inc"

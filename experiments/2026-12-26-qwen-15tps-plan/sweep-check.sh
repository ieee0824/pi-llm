#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
b=build/qwen-goal
a=${VC4ASM_DIR:-build/qwen-5tps/vc4asm}
mkdir -p "$b"
"$a/vc4asm" -V -C "$b/sweep.inc" "$a/share/vc4inc/vc4.qinc" "$p/sweep.qasm"
cmp "$b/sweep.inc" "$p/sweep.inc"
src=experiments/2026-12-23-sarashina-q4-gpu/qpu
tmp=$(mktemp -d "$b/sweep-replay.XXXXXX")
sed "s@../../../ja/sarashina/@$p/@" "$src/kernel_test.go" >"$tmp/kernel_test.go"
grep -Fq "os.Open(\"$p/" "$tmp/kernel_test.go"
cp "$p/sweep_test.go" "$tmp/"
go test -buildvcs=false -count=1 -v -run '^TestSweep$' "$tmp"/*_test.go

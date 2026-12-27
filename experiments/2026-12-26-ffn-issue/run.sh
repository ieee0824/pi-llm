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
# Use the existing interpreter without writing the shared build tree.
sed -e 's|../../../ja/sarashina/|./|' -e '/l, h := code\[pc\].lo, code\[pc\].hi/a\
        observe(l, h)
' -e 's/return math.Float32bits(math.Float32frombits(x) + math.Float32frombits(y))/return add32(x,y)/' \
   -e 's/return math.Float32bits(math.Float32frombits(x) - math.Float32frombits(y))/return add32(x,y^0x80000000)/' \
   -e 's/return math.Float32bits(math.Float32frombits(x) \* math.Float32frombits(y))/return mul32(x,y)/' experiments/2026-12-23-sarashina-q4-gpu/qpu/kernel_test.go > "$tmp/kernel_test.go"
test "$(grep -Ec 'return (add32|mul32)\(' "$tmp/kernel_test.go")" = 3
cp "$prev"/replay_test.go "$tmp/"
sed 's|../../qwen/boot/|../../../build/qwen/boot/|g' "$prev/layout_test.go" > "$tmp/layout_test.go"
sed 's|../inputs.bin|../../../build/qwen-ffn-redesign/inputs.bin|' "$prev/round_test.go" > "$tmp/round_test.go"
sed -e 's/"condense"/"shortback"/' -e 's/true, 1)/true, 2)/' -e '/got, c1 := executeRow/a\
                if c0.fpadd != c1.fpadd || c0.fpmul != c1.fpmul || c0.unif != c1.unif || c0.steps <= c1.steps { t.Fatalf("counters %+v %+v",c0,c1) }
' "$plan/condense_test.go" > "$tmp/issue_test.go"
FFN_CONFIRM= FFN_RTZ=yes QUICK=no go test -buildvcs=false -count=1 -timeout=30m -v -run '^TestCondense$' "$tmp"/*_test.go

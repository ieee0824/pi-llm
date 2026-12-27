#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
d=experiments/2026-12-26-ffn-single
p=experiments/2026-12-26-qwen-15tps-plan
old=experiments/2026-12-25-qwen-ffn-redesign
tmp=$(mktemp -d "$d/.run.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
asm=${VC4ASM_DIR:-build/qwen-5tps/vc4asm}
python3 "$d/generate.py" "$tmp"
for v in span1 lead leadbranch; do
  "$asm/vc4asm" -V -C "$tmp/gemv4qwen$v.inc" "$asm/share/vc4inc/vc4.qinc" "$tmp/$v.qasm" 2>"$tmp/msg" || { cat "$tmp/msg"; exit 1; }
  if test -s "$tmp/msg"; then cat "$tmp/msg"; exit 1; fi
done
cmp "$tmp/gemv4qwenspan1.inc" ja/sarashina/gemv4qwenspan1.inc
cmp "$tmp/gemv4qwenleadbranch.inc" "$d/gemv4qwenleadbranch.inc"
shasum -a 256 "$tmp/"*.inc | sed 's| .*/| |'
sed -n '/^sed -e /,/^test .*observe(l, h)/p' "$p/replay.sh" >"$tmp/instrument.sh"
src=experiments/2026-12-23-sarashina-q4-gpu/qpu
source "$tmp/instrument.sh"
cp "$old"/{layout,round,replay}_test.go "$p"/{chain,project,head}_test.go "$tmp/"
sed -i '' 's|../../../ja/sarashina/|./|' "$tmp/kernel_test.go"
sed -i '' 's|../../qwen/boot/model.sfm|../../../build/qwen/boot/model.sfm|g;s|\.\./inputs.bin|../../../build/qwen-ffn-redesign/inputs.bin|g;s|\.\./confirm-|../../../build/qwen-ffn-redesign/confirm-|g' "$tmp/"*_test.go
sed 's/verifyStreams(t, "condense", true, 1)/verifyStreams(t, "lead", false, 1); verifyStreams(t, "leadbranch", false, 1)/' "$p/condense_test.go" >"$tmp/single_test.go"
export FFN_RTZ=yes QUICK=no FFN_CONFIRM=${1:-}
if [[ $FFN_CONFIRM == fresh ]]; then
  export FFN_CONFIRM=
  cp ja/sarashina/gemv4qwenspan2.inc experiments/2026-12-26-ffn-issue/gemv4qwenshortback.inc "$tmp/"
  python3 "$d/fresh.py" "$tmp"
fi
go test -buildvcs=false -count=1 -timeout=15m -v -run '^TestCondense$' "$tmp"/*_test.go

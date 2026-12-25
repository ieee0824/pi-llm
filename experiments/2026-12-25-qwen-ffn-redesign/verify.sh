#!/bin/bash
# Offline check. Nothing in this script opens USB or loads a model.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-25-qwen-ffn-redesign
out=build/qwen-ffn-redesign/verify
mkdir -p "$out"
export LC_ALL=C
go test -count=1 -buildvcs=false "./$p/..."
go vet -buildvcs=false "./$p/..."
go build -buildvcs=false -o "$out/budget" "./$p/budget"
"$out/budget" >"$out/budget.tsv"
"$out/budget" -scenarios >"$out/scenarios.tsv"
"$out/budget" -traffic >"$out/traffic.tsv"
"$out/budget" -ceiling >"$out/ceiling.tsv"
"$out/budget" -span >"$out/span-ceiling.tsv"
"$out/budget" -choose-widths >"$out/choice.tsv"
bash "$p/verify-hardware.sh" "$p/device" "$out"
for name in development per-question widths budget scenarios traffic ceiling span-ceiling choice prices oracle heldout heldout-questions rotations long windows; do
    cmp "$p/$name.tsv" "$out/$name.tsv"
done
# QEMU does not implement VC4. Compare input, cached prefix, token IDs
# and both score words (no clocks), then check the separate ISA replay.
for name in read2 qwen-trio-ffn qwen-trio-ffn-span; do
    awk '/^PREFIX / || /^INPUT /{print} /^TOKEN /{print $1,$2,$3,$4,$5,$6} /^RESULT /{print $1,$2}' "$p/$name-sim.log" > "$out/$name-tokens.txt"
    test "$(grep -c '^RESULT ' "$out/$name-tokens.txt")" = 3
    test "$(grep -c '^TOKEN ' "$out/$name-tokens.txt")" = 12
    cmp "$out/read2-tokens.txt" "$out/$name-tokens.txt"
done
for c in 1 2 3; do
    awk '/^FFN\t/{sub(/^FFN\t/,"");print}' "$p/confirm-$c-span.log" | cmp "$p/span.tsv" -
    awk '/^AUDIT\tprefill/{sub(/^AUDIT\t/,"");print}' "$p/confirm-$c-wide.log" | cmp <(grep '^prefill' "$p/wide-layout.tsv") -
    awk 'BEGIN{print "part\tpositions\tvalues\tbit_mismatches\told_issues_longest\tnew_issues_longest\ttmu_longest\told_bytes\tnew_bytes"} /^EDGE\t/{sub(/^EDGE\t/,"");print}' "$p/confirm-$c-wide.log" | cmp "$p/edge.tsv" -
    grep -qx 'PASS' "$p/confirm-$c-span.log"
    grep -qx 'PASS' "$p/confirm-$c-wide.log"
done
echo "Verified 16 tables, 3 QEMU logs and 3 VC4 replays."

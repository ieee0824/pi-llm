#!/bin/bash
# Replay measurements without a board, model, training cache or compiler for ARM.
# No connection is opened. This intentionally does not read the four new prompts.
set -euo pipefail
export LC_ALL=C
cd "$(dirname "$0")/../.."
dir=experiments/2026-12-25-qwen-15tps
old=experiments/2026-12-25-qwen-10tps
out=build/qwen-15tps
mkdir -p "$out"
bash "$dir/summary.sh" > "$out/development.txt"
cmp "$dir/development.txt" "$out/development.txt"
awk 'NR>1 {
    if ($4=="5/5") {
        same++
        if ($8==268) {exact++; if ($3+0>bestExact) {bestExact=$3+0; e=$1}}
        if ($3+0>best) {best=$3+0; b=$1}
    }
} END {
    if (NR!=59 || same!=51 || exact!=26 || e!="tight" || b!="read2") exit 1
    printf "%d five-request logs, %d matching all sequences, %d also matching both ranks and scores\n", NR-1, same, exact
}' "$out/development.txt"
bash "$dir/report.sh" > "$out/direct.txt"
cmp "$dir/direct.txt" "$out/direct.txt"
bash "$dir/report.sh" --ids trio overlap tight fast short2 read2 > "$out/leaders.txt"
cmp "$dir/leaders.txt" "$out/leaders.txt"
for key in trio tight fast short2 read2; do
    printf '%s ' "$key"
    awk -f "$dir/cadence.awk" "$dir/$key-pair.log" "$dir/$key-prior.log"
done > "$out/latency.txt"
cmp "$dir/latency.txt" "$out/latency.txt"
awk -v detail=1 -f "$dir/cadence.awk" "$dir/read2-pair.log" "$dir/read2-prior.log" > "$out/read2-cadence.txt"
cmp "$dir/read2-cadence.txt" "$out/read2-cadence.txt"
for key in try3 depth3; do
    echo "$key"
    awk -f "$dir/third.awk" "$dir/$key-pair.log" "$dir/$key-prior.log"
done > "$out/third.txt"
cmp "$dir/third.txt" "$out/third.txt"
for trace in "$dir"/widths*-pair.log; do
    key=${trace##*/}; key=${key%-pair.log}
    awk -f "$dir/widths.awk" "$trace" > "$out/$key.txt"
    cmp "$dir/$key.txt" "$out/$key.txt"
done
# One 256-token generation and 12 older requests, in addition to the five.
for key in trio tight fast short2; do
    cross="$dir/$key-cross.log"
    if [[ $key = trio ]]; then cross="$old/trio-cross.log"; fi
    cat "$out/$key-5.log" "$dir/$key-long.log" "$cross" > "$out/$key-all.log"
done
"$out/compare" -target 15 -strict "$out/fast-5.log" "$out/read2-5.log" > "$out/read-vs-fast.txt"
"$out/compare" -target 15 -strict "$out/trio-all.log" "$out/tight-all.log" > "$out/all-strict.txt"
"$out/compare" -target 15 -ids "$out/trio-all.log" "$out/fast-all.log" "$out/short2-all.log" > "$out/all-ids.txt"
grep -q '^ complete_equal=18/18 compared_on_same_prefix=1100 selected=1100 second=1100 both_bits=1100 ' "$out/all-strict.txt"
grep -q 'FAULT qwen qpu=10 ' "$dir/read3-fault.log"
grep -q 'DEV error idle' "$dir/zip-handoff-blocked.log"
echo 'PASS 1100 IDs tight/fast/short2, tight both scores; fast vs read2 268/268 both scores'
echo 'PASS 12 counter tables and 3-position/2-position timing; timeout and blocked handoff excluded'
# The simulated mailbox lacks the board's clock control. Never use
# compare.go's hardware timing or clock checks for emulator results.
for key in standard qwen-trio-overlap qwen-trio-stream read2 gate-bank; do
    file="$dir/$key-sim.log"
    grep -q '^QEMU ready .*model=be34a60c layout=qw41' "$file"
    grep -q '質問を短くするか' "$file"
    awk '
        /^(INPUT|PREFIX|PIECE|TEXT) / { print }
        /^TOKEN / { ++n; print $1,$2,$3,$4,$5,$6 }
        /^STATS / { ++q; print $1,$2,$3 }
        END { if (n!=18 || q!=3) exit 1 }
    ' "$file" > "$out/$key.tokens"
    if [[ $key != standard ]]; then cmp "$out/standard.tokens" "$out/$key.tokens"; fi
done
echo 'PASS 5 QEMU CPU traces agree on input, cache reuse, 18 top-two IDs and scores, bytes and EOS'
go test -count=1 -buildvcs=false ./experiments/2026-12-23-sarashina-q4-gpu/qpu

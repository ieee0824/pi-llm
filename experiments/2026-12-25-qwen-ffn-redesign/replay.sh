#!/bin/bash
# The default uses the original FP32 semantics. All accesses outside the lane's
# real input set panic. Set FFN_RTZ=yes for the separate rounding check.
set -euo pipefail
cd "$(dirname "$0")/../.."
src=experiments/2026-12-23-sarashina-q4-gpu/qpu
here=experiments/2026-12-25-qwen-ffn-redesign
dest=build/qwen-ffn-redesign
mkdir -p "$dest"
tmp=$(mktemp -d "$dest/.replay.XXXXXX")
if [[ -n ${FFN_CONFIRM:-} ]]; then
    [[ $FFN_CONFIRM =~ ^[123]$ ]]
    [[ -s $dest/confirm-$FFN_CONFIRM.bin ]] || bash "$here/inputs.sh"
elif [[ ! -s $dest/inputs.bin ]]; then bash "$here/inputs.sh"; fi
sed '/l, h := code\[pc\].lo, code\[pc\].hi/a\
        observe(l, h)
' "$src/kernel_test.go" > "$tmp/kernel_test.go"
test "$(grep -c 'observe(l, h)' "$tmp/kernel_test.go")" = 1
sed -i.bak -e 's/return math.Float32bits(math.Float32frombits(x) + math.Float32frombits(y))/return add32(x,y)/' \
    -e 's/return math.Float32bits(math.Float32frombits(x) - math.Float32frombits(y))/return add32(x,y^0x80000000)/' \
    -e 's/return math.Float32bits(math.Float32frombits(x) \* math.Float32frombits(y))/return mul32(x,y)/' "$tmp/kernel_test.go"
test "$(grep -Ec 'return (add32|mul32)\(' "$tmp/kernel_test.go")" = 3
cp "$here/replay_test.go" "$here/round_test.go" "$tmp/"
if [[ ${1:-} == --full ]]; then
    export FFN_ALL=yes
    suffix=all
elif [[ $# -gt 0 ]]; then
    echo "usage: $0 [--full]" >&2
    exit 2
else
    suffix=quick
fi
if [[ -n ${FFN_CONFIRM:-} ]]; then suffix="confirm-$FFN_CONFIRM-$suffix"; fi
if [[ ${FFN_RTZ:-no} == yes ]]; then suffix="$suffix-rtz"; fi
if [[ ${FFN_FINAL:-no} == yes ]]; then suffix="$suffix-final"; fi
if [[ -n ${FFN_COMPARE:-} ]]; then
    [[ $FFN_COMPARE =~ ^[a-z0-9]+(,[a-z0-9]+)*$ ]]
    suffix="$suffix-$FFN_COMPARE"
fi
if [[ ${FFN_SPILL:-no} == yes ]]; then
    cp "$here/spill_test.go" "$here/wave_test.go" "$here/layout_test.go" "$tmp/"
    go test -timeout 30m -buildvcs=false -count=1 -v -run '^TestSpill$' "$tmp"/*_test.go | tee "$tmp/spill.log"
    awk '/^SPLIT\t/{sub(/^SPLIT\t/,"");print}' "$tmp/spill.log" > "$dest/spill-$suffix.tsv"
    test "$(wc -l < "$dest/spill-$suffix.tsv")" -eq 2
    exit 0
fi
if [[ ${FFN_WAVE:-no} == yes ]]; then
    cp "$here/wave_test.go" "$here/layout_test.go" "$tmp/"
    go test -timeout 30m -buildvcs=false -count=1 -v -run '^TestWave$' "$tmp"/*_test.go | tee "$tmp/wave.log"
    awk '/^WAVE\t/{sub(/^WAVE\t/,"");print}' "$tmp/wave.log" > "$dest/wave-$suffix.tsv"
    test "$(wc -l < "$dest/wave-$suffix.tsv")" -eq 8
    exit 0
fi
if [[ ${FFN_DELAY:-no} == yes ]]; then
    cp "$here/delay_test.go" "$here/layout_test.go" "$tmp/"
    sed -i.bak -e '/case 56:/a\
        collectRequest(0)
' -e '/case 60:/a\
        collectRequest(1)
' -e '/^\([[:space:]]*\)if s.queued == 0 {/i\
            collectLoad(0)
' -e '/^\([[:space:]]*\)if s.pending == 0 {/i\
            collectLoad(1)
' "$tmp/kernel_test.go"
    go test -buildvcs=false -count=1 -v -run '^TestDelay$' "$tmp"/*_test.go | tee "$tmp/delay.log"
    awk '/^DELAY\t/{sub(/^DELAY\t/,"");print}' "$tmp/delay.log" > "$dest/delay.tsv"
    test "$(wc -l < "$dest/delay.tsv")" -ge 137
    exit 0
fi
if [[ ${FFN_LAYOUT:-no} == yes ]]; then
    expected=13
    if [[ ${FFN_WIDE:-no} == yes ]]; then
        suffix="$suffix-wide"
        expected=19
    elif [[ ${FFN_LINEAR:-no} == yes ]]; then
        suffix="$suffix-linear"
        expected=19
    fi
    cp "$here/layout_test.go" "$tmp/"
    go test -timeout 10m -buildvcs=false -count=1 -v -run '^Test(Prefill|Edge)$' "$tmp"/*_test.go | tee "$tmp/audit.log"
    awk 'BEGIN{print "test\tpositions\tvalues\tbit_mismatches\tmax_abs"} /^AUDIT\t/{sub(/^AUDIT\t/,"");print}' "$tmp/audit.log" > "$dest/layout-$suffix.tsv"
    awk 'BEGIN{print "part\tpositions\tvalues\tbit_mismatches\told_issues_longest\tnew_issues_longest\ttmu_longest\told_bytes\tnew_bytes"} /^EDGE\t/{sub(/^EDGE\t/,"");print}' "$tmp/audit.log" > "$dest/edge-$suffix.tsv"
    test "$(wc -l < "$dest/edge-$suffix.tsv")" -eq 5
    test "$(wc -l < "$dest/layout-$suffix.tsv")" -eq "$expected"
    exit 0
fi
go test -timeout 90m -buildvcs=false -count=1 -v -run '^Test(FFN|Round|ByteMask)$' "$tmp/kernel_test.go" "$tmp/replay_test.go" "$tmp/round_test.go" | tee "$tmp/$suffix.log"
awk '/^FFN\t/{sub(/^FFN\t/,""); print}' "$tmp/$suffix.log" > "$dest/$suffix.tsv"
test "$(wc -l < "$dest/$suffix.tsv")" -ge 13

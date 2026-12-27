#!/bin/bash
# Compare the actual attention binaries, including uniform and TMU reads.
set -euo pipefail
cd "$(dirname "$0")/../.."
r=experiments/2026-12-23-sarashina-q4-gpu/qpu
d=experiments/2026-12-25-qwen-ffn-redesign
p=experiments/2026-12-26-qwen-15tps-plan
b=build/qwen-goal
mkdir -p "$b"
tmp=$(mktemp -d "$b/stable.XXXXXX")
sed -e 's/return math.Float32bits(math.Float32frombits(x) + math.Float32frombits(y))/return add32(x,y)/' \
    -e 's/return math.Float32bits(math.Float32frombits(x) - math.Float32frombits(y))/return add32(x,y^0x80000000)/' \
    -e 's/return math.Float32bits(math.Float32frombits(x) \* math.Float32frombits(y))/return mul32(x,y)/' \
    "$r/kernel_test.go" > "$tmp/kernel_test.go"
sed -e 's/lane{uniform: u,/lane{uniform: u, deep: fourRequests, limit: 4,/' \
    -e 's/p\[i\].queued != 0/p[i].pending != 0 || p[i].queued != 0/' \
    -e '/s.issue(l, h, r)/a\
            peakSecond = max(peakSecond, s.pending)
'   -e '/case 3:$/i\
            case 11:\
                if s.pending == 0 {panic("empty TMU1")}\
                s.r[4] = s.second[0]\
                copy(s.second[:],s.second[1:])\
                s.pending--
' \
    -e 's/cond != 6 \&\& cond != 15/cond != 6 \&\& cond != 7 \&\& cond != 15/' \
    -e 's/cond == 6 \&\& p\[0\].negative !=/(cond == 6 || cond == 7) \&\& p[0].negative !=/' \
    -e 's/cond == 15 || cond == 6/cond == 7 \&\& !p[0].negative || cond == 15 || cond == 6/' \
    -e '/op := code\[pc\]/a\
        issueCount++
' -e '/return out$/i\
            attentionReads = nil; for i := range p { attentionReads = append(attentionReads,p[i].requests...) }
' "$r/attention_test.go" > "$tmp/attention_test.go"
test "$(grep -Ec 'return (add32|mul32)\(' "$tmp/kernel_test.go")" = 3
test "$(grep -c 'cond == 7' "$tmp/attention_test.go")" = 2
test "$(grep -c 'empty TMU1' "$tmp/attention_test.go")" = 1
cp "$p"/stable_test.go "$d"/round_test.go "$tmp/"
for mode in no yes; do
    FFN_RTZ=$mode go test -buildvcs=false -count=1 -timeout=12m -v -run '^TestStable$' "$tmp"/*_test.go
done

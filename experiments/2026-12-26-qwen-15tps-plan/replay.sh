#!/bin/bash
# Run the same VC4 subset interpreter as the earlier FFN study.
set -euo pipefail
cd "$(dirname "$0")/../.."
d=experiments/2026-12-25-qwen-ffn-redesign
p=experiments/2026-12-26-qwen-15tps-plan
src=experiments/2026-12-23-sarashina-q4-gpu/qpu
dst=build/qwen-ffn-redesign
mkdir -p "$dst"
test -s "$dst/inputs.bin" || bash "$d/inputs.sh"
tmp=$(mktemp -d "$dst/.chain.XXXXXX")
sed -e '/l, h := code\[pc\].lo, code\[pc\].hi/a\
        observe(l, h)
' -e 's/return math.Float32bits(math.Float32frombits(x) + math.Float32frombits(y))/return add32(x,y)/' \
   -e 's/return math.Float32bits(math.Float32frombits(x) - math.Float32frombits(y))/return add32(x,y^0x80000000)/' \
   -e 's/return math.Float32bits(math.Float32frombits(x) \* math.Float32frombits(y))/return mul32(x,y)/' "$src/kernel_test.go" > "$tmp/kernel_test.go"
test "$(grep -Ec 'return (add32|mul32)\(' "$tmp/kernel_test.go")" = 3
test "$(grep -c 'observe(l, h)' "$tmp/kernel_test.go")" = 1
cp "$d"/{layout,round}_test.go "$p"/{chain,project,head}_test.go "$tmp/"
# QKV is one 1152-row panel. Main FFN/O panels still use 768 or 1536.
sed '/pitch := 768/a\
    if rows == 1152 { pitch=1152 }
' "$d/replay_test.go" > "$tmp/replay_test.go"
test "$(grep -c 'if rows == 1152' "$tmp/replay_test.go")" -eq 1
case ${1:-chain} in
    snapshot) cp "$p/snapshot_test.go" "$tmp/"; run=TestSnapshot ;;
    lex) cp "$p/lex_test.go" "$tmp/"; run=TestLex ;;
    cluster) cp "$p/cluster_test.go" "$tmp/"; run=TestCluster ;;
    peel) cp "$p/peel_test.go" "$tmp/"; run=TestPeel ;;
    prefix) cp "$p/prefix_test.go" "$tmp/"; run=TestPrefix ;;
    prefixmore) cp "$p/prefix_test.go" "$tmp/"; run=TestPrefixMore ;;
    solo) cp "$p/prefix_test.go" "$tmp/"; run=TestSinglePrefix ;;
    condense) cp "$p/condense_test.go" "$tmp/"; run=TestCondense ;;
    dual) cp "$p/condense_test.go" "$tmp/"; run=TestDualPrepared ;;
    duplex) cp "$p/condense_test.go" "$tmp/"; run=TestDuplex ;;
    duplex2) cp "$p/condense_test.go" "$tmp/"; run=TestDuplexPair ;;
    ahead8) cp "$p/condense_test.go" "$tmp/"; run=TestAhead8 ;;
    warm) cp "$p/warm_test.go" "$tmp/"; run=TestWarmInput ;;
    stream) cp "$p/stream_test.go" "$tmp/"; run=TestEdgeRead ;;
    chain) run=TestChain ;;
    project) run=TestProject ;;
    head) run=TestRawHead ;;
    *) exit 2 ;;
esac
FFN_RTZ=yes go test -buildvcs=false -count=1 -timeout=30m -v -run "^$run\$" "$tmp"/*_test.go

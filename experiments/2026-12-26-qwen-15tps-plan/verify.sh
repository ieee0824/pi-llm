#!/bin/bash
# Recreate the reports from the immutable traces. No USB or network.
set -euo pipefail
export LC_ALL=C
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
t=experiments/2026-12-25-qwen-trio-penalty
b=build/qwen-goal
mkdir -p "$b"
tmp=$(mktemp -d "$b/verify.XXXXXX")
args=()
case ${1:-} in
    "") ;;
    --tokenizer) args=(-tokenizer build/asm-comparison/qwen-0.5b) ;;
    *) echo "usage: bash $0 [--tokenizer]" >&2; exit 2 ;;
esac
shasum -a 256 -c "$p/heldout.sha256"
bash "$p/analyze.sh"
test ! -s "$tmp/seen"
: > "$tmp/seen"
while read -r key modes blocks; do
    case $key in \#*|"") continue ;; esac
    dirs=()
    for name in $blocks;do
        [[ $name =~ ^[a-z0-9-]+$ ]]
        file="$p/device/$name.tar.gz"
        dir="$tmp/$name"
        mkdir "$dir"
        tar -tzf "$file" | awk '
            !/^(image\.txt|order\.txt|before\.txt|after\.txt|warm\.log|boot\.log|[1-9][0-9]*-[AD]\.log)$/ || seen[$0]++ {exit 1}
        '
        tar -tvzf "$file" | awk 'substr($0,1,1)!="-" {exit 1}'
        tar -xzf "$file" -C "$dir"
        echo "$file" >> "$tmp/seen"
        dirs+=("$dir")
    done
    for mode in ${modes//,/ };do
        case $mode in
            table) tab=$key ;;
            phases|prices) if [[ "$key" == instrument ]];then tab=$mode;else tab=$key-$mode;fi ;;
            *) tab=$key-$mode ;;
        esac
        "$b/measure" ${args[@]+"${args[@]}"} -mode "$mode" "${dirs[@]}" > "$tmp/$tab.tsv"
        cmp "$tmp/$tab.tsv" "$p/tables/$tab.tsv"
    done
    echo "$key OK"
done < "$p/studies.txt"
printf '%s\n' "$p"/device/*.tar.gz > "$tmp/expected"
sort "$tmp/seen" > "$tmp/used"
cmp "$tmp/expected" "$tmp/used"
bash "$p/layout.sh" "$p/tables/layout.tsv" "$tmp"
bash "$p/check-plan.sh" "$tmp"
v=$(awk 'NR==3 {print $1}' "$p/tables/frozen.tsv")
bash "$p/frozen-check.sh" "$tmp"/combo{1,2}-{old,"$v"}/image.txt \
    "$tmp"/final*-*/image.txt "$tmp"/long*-*/image.txt "$tmp"/metering{1,2}-"$v"/image.txt
go run -buildvcs=false "$p/select.go" "$p/tables" > "$tmp/select.tsv"
cmp "$p/tables/select.tsv" "$tmp/select.tsv"
go run -buildvcs=false "$p/select.go" "$p/tables" extra > "$tmp/select-extra.tsv"
cmp "$p/tables/select-extra.tsv" "$tmp/select-extra.tsv"
controls=()
for meta in "$tmp"/*/image.txt; do
    if grep -q '^variant=old .*stage=dev .*order=.*D' "$meta";then
        controls+=("${meta%/*}")
    fi
done
"$b/measure" ${args[@]+"${args[@]}"} -mode stability "${controls[@]}" > "$tmp/stability.tsv"
cmp "$p/tables/stability.tsv" "$tmp/stability.tsv"
go test -buildvcs=false "$p/scale/"*.go
go test -buildvcs=false ./"$p/layout"
if test -r build/qwen/boot/model.sfm; then
    go run -buildvcs=false "$p/scale/main.go" build/qwen/boot/model.sfm >"$tmp/scale.tsv"
    cmp "$p/tables/scale.tsv" "$tmp/scale.tsv"
else
    echo 'H5: model.sfm is absent, only the synthetic codec round trips were checked' >&2
fi
# Each simulation is CPU-only. Compare the prompt, 7 greedy choices and the
# bits of both leaders. The emulated clock does not enter a speed table.
signature() {
    awk '/^INPUT / {i++;print} /^TOKEN / {t++;print $1,$2,$3,$4,$5,$6}
        /^PIECE / {p++;print} /^RESULT / {r++; print $1,$2,$NF}
        END {if(i!=1 || t!=7 || p!=7 || r!=1)exit 1}' "$1"
}
sims=0
for k in 1.00 1.20;do
    signature "$t/sim/ones-$k.log" > "$tmp/ref"
    for sim in "$p"/sim/*ones-"$k".log;do
        grep -Eq '^QEMU ready .*model=be34a60c layout=qw41$' "$sim"
        grep -q "^greedy repeat_penalty=$k repeat_ngram=4 " "$sim"
        signature "$sim" > "$tmp/actual"
        cmp "$tmp/actual" "$tmp/ref"
        ((sims+=1))
    done
done
echo "$sims QEMU traces OK"
for v in joinpass joinpassr joinadd joinaddr jointurn jointurnr;do
    chat="$p/sim/$v-chat.log"
    crc=$(sed -n 's/^QEMU ready .*image=\([0-9a-f]*\) model=.*/\1/p' "$p/sim/$v-ones-1.00.log")
    [[ $crc =~ ^[0-9a-f]{8}$ ]]
    grep -q "^QEMU ready .*image=$crc model=be34a60c layout=qw41$" "$p/sim/$v-ones-1.20.log"
    grep -q "QEMU ready .*image=$crc model=be34a60c layout=qw41$" "$chat"
    grep -qx 'PASS' "$chat"
    grep -q "4,096.*質問を短くするか" "$chat"
    awk '
        $1=="INPUT" {n++; print}
        $1=="TOKEN" {k++;print $1,$2,$3,$4,$5,$6}
        $1=="PREFIX" {p=p ":" $2; print}
        $1=="RESULT" {r=r ":" $2; print $1,$2}
        END{if(n!=3 || k!=18 || p!=":0:24:40" || r!=":tokens=2:tokens=8:tokens=8")exit 1}
    ' "$chat" > "$tmp/$v.chat"
    cmp "$tmp/joinpass.chat" "$tmp/$v.chat"
done
echo "6 QEMU sessions OK"
# All historical images with both dispatch selectors pre-dating H3e must
# remain excluded from the board runner. Preserve their CPU-only results.
for v in relaymax staged staged2 passo passadd turnadd;do
    crc=$(sed -n 's/^QEMU ready .*image=\([0-9a-f]*\) model=.*/\1/p' "$p/sim/$v-ones-1.00.log")
    [[ $crc =~ ^[0-9a-f]{8}$ ]]
    grep -q "^QEMU ready .*image=$crc model=be34a60c layout=qw41$" "$p/sim/$v-ones-1.20.log"
    grep -Eq "(^  |\|)$crc(\||\))" "$p/board.sh"
done
grep -q 'CHAIN down outputs=43008 .*mismatches=0' "$p/chain-replay.log"
grep -q 'CHAIN gate outputs=245760 .*mismatches=0' "$p/chain-replay.log"
grep -q 'PROJECT q .*outputs=55296 .*mismatch=0' "$p/project-replay.log"
grep -q 'PROJECT o .*outputs=36864 .*mismatch=0' "$p/project-replay.log"
test "$(grep -c '^HEAD .*mismatches=0$' "$p/head-replay.log")" -eq 4
test "$(grep -c '^PASS ARM1176 ' "$p/feed-replay.log")" -eq 2
grep -q '^PASS ARM1176 raw head paired 34 ' "$p/head-arm.log"
grep -qi '^condense outputs=221184 reads=30965760 .*mismatch=0$' "$p/condense-replay.log"
grep -q '^PASS ARM1176 wide single' "$p/condense-arm.log"
grep -q '^peel1 cuts=2 outputs=221184 reads=30965760 mismatch=0$' "$p/peel-replay.log"
grep -q '^peel2 cuts=2 outputs=442368 reads=30965760 mismatch=0$' "$p/peel-replay.log"
grep -q '^PASS ARM1176 peel gate, 24 layers x 12 workers' "$p/peel-dispatch.log"
grep -q '^PASS cascade four panels 720 singles, 360 pairs, 36 errors, 12 cancellations$' "$p/cascade-arm.log"
grep -q '^PASS overfeed four panels 720 singles, 360 pairs, 38 errors, 12 cancellations$' "$p/cascade-arm.log"
for mode in cascade overfeed;do
    grep -q "^PASS ARM1176 $mode gate/up, 24 layers x 12 workers, four panels, two widths, tags, bounds$" "$p/cascade-dispatch.log"
done
for mode in angles heads scatter turnmix;do
    grep -q "^PASS $mode all 4096 positions x 1152 words, FPSCR, 32/64/896/1792 scatter, 2784 nonfinite, guards$" "$p/rotary-arm.log"
done
for mode in addo adddown addboth addnear;do
    grep -q "^PASS $mode 24 layers x O/down x single/pair, lengths 8..896, 192 nonfinite, guards" "$p/residual-arm.log"
done
for mode in adddirect addturn addcopy;do
    grep -qx "PASS $mode ARM1176 24 layers, O and down, solo and both pair layouts, feed reuse, copy, add, guards, errors, cancellations" "$p/transfer-arm.log"
done
for mode in entries entriesorder entrieslex;do
    grep -qx "PASS ARM1176 $mode 8 queues, 88 launch addresses, uniform order, single and paired tails" "$p/entries-after.log"
done
grep -qx 'dispatch failure line/status=32' "$p/entries-before.log"
grep -qx 'PASS ARM1176 entriesold rejected overwritten entry at line 32' "$p/entries-negative.log"
grep -qx 'PASS ARM1176 relayjobs1old rejected overwritten entry at line 32' "$p/entries-handoff.log"
bash "$p/linked.sh" --saved
for mode in snapshotold snapshot;do
    grep -Fqx "PASS ARM1176 $mode 96 captured queues (QPU execution must be verified separately)" "$p/snapshot.log"
done
grep -Fxq 'negative control wrong addresses=192, corrected=0' "$p/snapshot.log"
grep -Fxq 'linked=10 programs=6 single=21504 pair=43008 weight_reads=32686080 seed_reads=55296 mismatches=0' "$p/snapshot.log"
for mode in relayjobs1 relayjobs2 relayjobs2old; do
    grep -qx "PASS ARM1176 $mode 24 layers, descriptors to queue, uniform and program addresses, sentinels, faults" "$p/entries-handoff.log"
done
tar -xOzf "$p/interrupted/transfer1-passo.tar.gz" warm.log |grep -q 'ERROR gpu-solo-down'
for mode in peelcopy peellong peel; do
    grep -q "^PASS $mode gate panels 720 singles, 360 pairs, 28 errors, 8 cancellations$" "$p/peel-arm.log"
done
grep -q '^PASS ARM1176 ranking trials=96 .*moments=480 ' "$p/scores.log"
for mode in alternate halves;do
    grep -q "^$mode outputs=221184 reads=30965760 .*mismatch=0$" "$p/duplex.log"
done
for mode in stripe1 stripe2 stripe1p stripe2p;do
    grep -q "^PASS ARM1176 $mode 12 programs x 12 " "$p/stripe.log"
done
for mode in prefix8 prefix12 prefix16;do
    grep -q "^PASS ARM1176 $mode 24 layers x 12 " "$p/prefix-arm.log"
    grep -q "^$mode outputs=36864 reads=14045184 .* mismatch=0$" "$p/prefix-replay.log"
done
for mode in prefix18 prefix20 prefix22 prefix24 prefix28;do
    grep -q "^PASS ARM1176 $mode 24 layers x 12 " "$p/prefixmore-arm.log"
    grep -q "^$mode outputs=36864 reads=14045184 .* mismatch=0$" "$p/prefixmore-replay.log"
done
for mode in combined16 combined28;do
    grep -q "^PASS ARM1176 $mode 24 layers x 12 " "$p/combined-arm.log"
done
grep -q '^PASS ARM1176 RMS sums 128 trials' "$p/sums-arm.log"
grep -q '^PASS base/four/paired 24 layers x2 positions x2 tiles, 608 lengths, 1024 errors' "$p/short-arm.log"
for mode in old leadback shortback mix5; do
    grep -qx "PASS $mode embedded base 112 bytes" "$p/short-arm.log"
done
grep -qx "PASS four embedded four 412 bytes" "$p/short-arm.log"
for mode in paired unrolled shortmix; do
    grep -qx "PASS $mode embedded paired 416 bytes" "$p/short-arm.log"
done
grep -q '^PASS ARM1176 wide single' "$p/mix5-arm.log"
grep -q '^PASS ARM1176 mix5-feed' "$p/mix5-arm.log"
for mode in order1 order2 order3; do
    grep -q "^PASS ARM1176 $mode 4096 singles, 4095 pairs," "$p/order-arm.log"
done
grep -q '^ahead8 outputs=18432 reads=14008320 code=2904B issues=36214->36072 mismatch=0$' "$p/ahead8-replay.log"
for mode in ahead8 mix8; do
    grep -q "^PASS ARM1176 $mode 24 layers x 12 workers, raw down, packed pairs and unrelated projections$" "$p/ahead8-arm.log"
done
for mode in fan10 fan12; do
    grep -q "^PASS ARM1176 $mode 4096 singles, 4095 pairs," "$p/fan-arm.log"
done
for mode in bridge bridgepld; do
    grep -q "^PASS ARM1176 $mode 24 layers, direct main and tail, same address normal, 7168 invalid floats, 11 invalid jobs" "$p/bridge-arm.log"
done
for mode in batch64 batch128 batch384 batch512 batch768 batch1152;do
    grep -q "^PASS ARM1176 $mode " "$p/tune-arm.log"
done
for mode in solo12 solo20 solo28;do
    grep -q "^PASS ARM1176 $mode 24 " "$p/solo-arm.log"
    grep -q "^$mode outputs=18432 reads=14026752 .* mismatch=0$" "$p/solo-replay.log"
done
grep -q '^PASS ARM1176 fringe single gate/up and down' "$p/fringe-arm.log"
for mode in hint64 hint32; do
    grep -q "^PASS ARM1176 $mode paired down" "$p/stream-arm.log"
    grep -q "^$mode outputs=6144 weights=2334720 hints=463872 mismatch=0$" "$p/stream.log"
done
for mode in alternate2 halves2;do
    grep -q "^$mode outputs=442368 reads=30965760 .* mismatch=0$" "$p/duplex2.log"
done
for mode in cluster12 cluster1 cluster2 cluster3 cluster4 cluster6;do
    grep -q "^PASS ARM1176 $mode " "$p/cluster-arm.log"
    grep -q "^$mode[[:space:]]test sfm::stripe::tests::model_round_trip .* ok " "$p/cluster-round.log"
    grep -q "^$mode reads=65157120 decode=663552 prefill=85248 mismatch=0$" "$p/cluster.log"
done
grep -qx 'PASS ARM1176 bounded checked copy and product, ranges 8..4864, non-finite, guards and FPSCR' "$p/bounded-arm.log"
for mode in lines64 lines128 lines192 fetch0 fetch32 fetch64 fetch128;do
    grep -q "^$mode PLD " "$p/hints.log"
done
test "$(grep -c '^PASS ARM1176 ' "$p/hints.log")" -eq 7
for mode in fetch96 fetch160 fetch192 fetch224 fetch256 fetch320 fetchc fetchm;do
    grep -q "^$mode PLD " "$p/range-arm.log"
    grep -q "^PASS ARM1176 $mode checked copy " "$p/range-arm.log"
done
for mode in touch32 touch64 early32 early64 early96 early128; do
    grep -q "^$mode PLD " "$p/touch-arm.log"
    grep -q "^PASS $mode wide gate 720 singles, 360 pairs, 20 errors, 6 cancellations$" "$p/touch-arm.log"
done
for mode in rankread pickread vocabread;do
    grep -q "^PASS ARM1176 $mode " "$p/vocab-arm.log"
done
for mode in lex lexread; do
    grep -q "^PASS ARM1176 $mode " "$p/lex-arm.log"
    grep -q "^$mode[[:space:]]test sfm::stripe::tests::model_round_trip .* ok 37$" "$p/lex-round.log"
done
for mode in lexwords lextile; do
    grep -q "^$mode[[:space:]]test sfm::stripe::tests::model_round_trip .* ok 38$" "$p/packing-round.log"
done
for mode in spanwarm linewarm downwarm matwarm;do
    grep -q "^PASS ARM1176 $mode 24 layers, 12 workers, 1536/3072/4608+768 rows, input limits and raw singles$" "$p/warm-arm.log"
done
for mode in spanwarm linewarm;do
    grep -q "^$mode outputs=442368 reads=30965760 hints=774144 size=.* mismatch=0$" "$p/warm-replay.log"
done
grep -q '^warm2 outputs=36864 reads=14008320 hints=700416 size=.* mismatch=0$' "$p/warm-replay.log"
grep -qx PASS "$p/warm-replay.log"
for mode in base skip next wide price mask;do
    grep -qx "PASS $mode scalar/paired A/D accepted, rejected, cutoff, CTX 4095/4096, EOS, cancellation, restart" "$p/boundary.log"
done
for mode in relayp8 relayp28 relays12 relays28 relaybothp relayboths; do
    grep -q "^PASS ARM1176 $mode 24 layers x 12 workers, " "$p/relay-arm.log"
done
for mode in panel256 panelreg;do
    grep -qx "PASS $mode four panels 720 singles, 360 pairs, 38 errors, 12 cancellations" "$p/panel-arm.log"
    grep -qx "PASS ARM1176 $mode 24 layers x 9728 values, two banks, guards, bad calls, nonfinite inputs and FPSCR" "$p/panel-dispatch.log"
done
for mode in fill16 fill32 fillarm;do
    grep -q "^PASS ARM1176 $mode 2816 fills, .* guards, FPSCR$" "$p/fill-arm.log"
done
grep -qx 'PASS ARM1176 storearm 2816 fills, 0..65 and 22 sizes, 16 alignments, both sentinels, guards, FPSCR' "$p/storearm-dispatch.log"
awk 'NR>1 {if (NF!=6 || x[$1,$2]++) exit 1} END{if(NR!=21)exit 1}' "$p/tables/fill-code.tsv"
for counts in "gather 1344 190848" "rank 182 252000" "decode 6912 645120" "prefill 49920 1827840"; do
    read -r phase outputs reads <<< "$counts"
    grep -q "^$phase outputs=$outputs reads=$reads mismatch=0$" "$p/lex-replay.log"
done
awk '
  NR==1 {next}
  NF!=13 || ($1!="true" && $1!="false") || $2<1 || $2>3 || seen[$1,$2,$3]++ {exit 1}
  $11!=$6 || $12!=$7 || $13!=$10 {exit 1}
  $2>1 && ($9>=$6 || $10>=$8) {exit 1}
  $2>1 && $3=="decreasing" && $8>=$6 {exit 1}
  END{if(NR!=31)exit 2}
' "$p/stable-replay.txt"
cut -d' ' -f1-13 "$p/queues-replay.txt" >"$tmp/queues-base"
grep -qx 'PASS ARM1176 bus 12 opcodes, read checksums, width 1/2 rotation, counter mapping, invalid jobs, reset' "$p/bus-arm.log"
grep -qx 'PASS ARM1176 mirror 768 jobs, all 4608 x 1/2 stripes, bounds, invalid lane, late mismatch' "$p/mirror-arm.log"
grep -qx 'PASS ARM1176 sweep 6 strides, 12 workers, 16 lanes, 3360 requests, bounds, invalid stride, last lane' "$p/sweep-arm.log"
for v in dual1 dual4; do
    grep -qx "$v outputs=221184 reads=30965760 code=2520B issues=37314->35310 mismatch=0" "$p/dual-replay.log"
    awk -v v="$v" '$1==v { getline; if($0~/^PASS ARM1176 wide single, 24 layers, staged and stale references, guards, alternate paths$/) ok++ } END {exit ok!=1}' "$p/dual-arm.log"
done
for v in concur serial;do
    grep -qx "PASS $v 2 widths, 4 banked and 4 ordinary jobs, success and failure" "$p/handoff.log"
done
for step in 64 128 192 256 384 768;do
    grep -qx "sweep stride=${step}B words=645120 issues=12193 outputs=192 mismatch=0" "$p/sweep-replay.log"
done
cmp "$tmp/queues-base" "$p/stable-replay.txt"
awk 'NR>1 && (NF!=15 || $13!=$14 || $13!=$15) {exit 1}' "$p/queues-replay.txt"
echo "Replayed $(wc -l <"$tmp/seen" | tr -d ' ') device blocks under $tmp"

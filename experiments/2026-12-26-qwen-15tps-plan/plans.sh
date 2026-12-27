#!/bin/bash
# Print the predeclared block order. No device access.
set -euo pipefail
plan=${1:?provide a study listed in README.md}
shift
block() { printf '%s\t%s\t%s\t%s\t%s\n' "$@"; }
pairs() {
    local label=$1 stage=$2 mode=$3 v i
    shift 3
    local list=("$@")
    for v in "${list[@]}"; do
        [[ $v =~ ^[a-z0-9-]+$ ]]
        block "$v" "$stage" "$mode" 1 "${label}1-$v"
    done
    for ((i=${#list[@]}-1;i>=0;i--)); do
        v=${list[$i]}
        block "$v" "$stage" "$mode" 2 "${label}2-$v"
    done
}
case $plan in
    route) pairs route dev D old skip next wide price ;;
    aux)
        for v in old bank1 bank2 banks borrow prefetch inputs clean qkv o project feed tile stable3 stable rotate steady head; do
            block "$v" dev D 1 "aux1-$v"
        done ;;
    lanes)
        for v in old condense alternate halves stripe1 stripe2; do
            block "$v" dev D 1 "lanes1-$v"
        done ;;
    scans)
        for v in old ranked bands scores;do
            block "$v" dev D 1 "scans1-$v"
        done ;;
    prefix)
        for v in old prefix8 prefix12 prefix16; do
            block "$v" dev D 1 "pre1-$v"
        done ;;
    prefixmore)
        for v in old prefix16 prefix18 prefix20 prefix22 prefix24 prefix28; do
            block "$v" dev D 1 "pmore1-$v"
        done ;;
    hints)
        for v in old prefetch lines64 lines128 lines192 fetch0 fetch32 fetch64 fetch128; do
            block "$v" dev D 1 "hints1-$v"
        done ;;
    range)
        for v in old fetch128 fetch96 fetch160 fetch192 fetch224 fetch256 fetch320 fetchc fetchm;do
            block "$v" dev D 1 "range1-$v"
        done ;;
    peel)
        for v in old banks peelcopy peellong peel;do
            block "$v" dev D 1 "peel1-$v"
        done ;;
    residual)
        for v in old addo adddown addboth addnear;do
            block "$v" dev D 1 "residual1-$v"
        done ;;
    queues)
        for v in steady flowkv kvpair kvburst;do block "$v" dev D 1 "queues1-$v"; done ;;
    cluster)
        for v in old cluster12 cluster1 cluster2 cluster3 cluster4 cluster6; do
            block "$v" dev D 1 "local1-$v"
        done ;;
    vocab)
        for v in old rankread pickread vocabread; do
            block "$v" dev D 1 "vocab1-$v"
        done ;;
    touch)
        for v in old banks touch32 touch64 early32 early64 early96 early128; do
            block "$v" dev D 1 "touch1-$v"
        done ;;
    cover)
        for v in old cover stable3 cover3 steady flowkv; do
            block "$v" dev D 1 "cover1-$v"
        done ;;
    lex)
        for v in old lex pickread lexread; do
            block "$v" dev D 1 "lex1-$v"
        done ;;
    refine) pairs refine dev D old inputs mix5 ;;
    relay) pairs relay dev D old cascade mix5 overfeed ;;
    traffic) pairs traffic dev D width5 bus ;;
    mirror) pairs mirror dev D width5 mirror ;;
    sweep) pairs sweep dev D width5 sweep ;;
    clocks) block clocks dev D 1 clocks1-clocks ;;
    handoff) pairs handoff dev D concur serial ;;
    poll) pairs poll dev D width5 pause ;;
    dual) pairs dual dev D width5 dual1 dual4 ;;
    duplex2)
        for v in old alternate2 halves2; do block "$v" dev D 1 "duplex1-$v"; done ;;
    sums)
        for v in old sums accum mac; do block "$v" dev D 1 "sums1-$v"; done ;;
    order)
        for v in steady order1 order2 order3; do block "$v" dev D 1 "order1-$v"; done ;;
    fan)
        for v in steady fan10 fan12; do block "$v" dev D 1 "fan1-$v"; done ;;
    bridge)
        for v in mix5 bridge bridgepld mixangle turnbridge; do block "$v" dev D 1 "bridge1-$v"; done ;;
    solo)
        for v in borrow solo12 solo20 solo28;do block "$v" dev D 1 "solo1-$v"; done ;;
    tune)
        for v in mix5 batch64 batch128 batch384 batch512 batch768 batch1152;do block "$v" dev D 1 "tune1-$v"; done ;;
    rotary)
        for v in old angles heads scatter turnmix;do block "$v" dev D 1 "rotary1-$v"; done ;;
    perf)
        # Pass two was repeated in full after a USB disconnect.
        pairs perf dev D width0 width5 | sed 's/perf2-/perf2r-/' ;;
    ahead)
        for v in old ahead8 mix5 mix8; do block "$v" dev D 1 "ahead1-$v"; done ;;
    packing)
        for v in lex lexwords lextile; do block "$v" dev D 1 "packing1-$v"; done ;;
    warm)
        for v in old spanwarm linewarm downwarm matwarm; do block "$v" dev D 1 "warm1-$v"; done ;;
    fill)
        for v in overfeed fill16 fill32 fillarm; do block "$v" dev D 1 "fill1-$v"; done ;;
    panel)
        for v in overfeed panel256 panelreg; do block "$v" dev D 1 "panel1-$v"; done ;;
    cascade)
        for v in old peel cascade mix5 overfeed; do block "$v" dev D 1 "cascade1-$v"; done ;;
    short)
        for v in old shortback leadback four paired unrolled mix5 shortmix; do
            block "$v" dev D 1 "short1-$v"
        done ;;
    fringe)
        for v in old fringe; do block "$v" dev D 1 "fringe1-$v"; done ;;
    stream)
        for v in old hint64 hint32; do block "$v" dev D 1 "stream1-$v"; done ;;
    budget) pairs budget dev AD mix5 mixprobe ;;
    combined)
        case ${1:?joinpass, joinadd or jointurn} in
            joinpass|joinadd|jointurn) pairs combined dev D old plain overfeed staged3 "$1" ;;
            *) echo "use the selected transfer variant without price" >&2; exit 2 ;;
        esac ;;
    transfer) pairs transfer dev D passo2 passadd2 turnadd2 ;;
    metering) pairs metering dev AD "${1:?selected variant}" meter ;;
    combo) pairs combo check AD old "${1:?G}" price "${2:?G+R}" ;;
    check) pairs check check AD old "${1:?challenger}" ;;
    long) pairs long long D old "${1:?challenger}" ;;
    pairs) pairs "${1:?label}" dev D old "${@:2}" ;;
    final)
        v=${1:?challenger}
        [[ $v =~ ^[a-z0-9-]+$ && $v != old ]]
        p=0
        for order in 1243 2314 3421 4132; do
            ((p+=1))
            for ((j=0;j<4;j++)); do
                i=${order:j:1}
                if ((i<=2));then variant=old;else variant=$v;fi
                if ((i%2==1));then setting=A;else setting=D;fi
                block "$variant" final "$setting" "$p" "final$p-$i"
            done
        done ;;
    *) exit 2 ;;
esac

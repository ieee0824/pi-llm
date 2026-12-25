#!/bin/bash
# Verify every decoded ID and the top two logit bit patterns for each pair.
set -euo pipefail
cd "$(dirname "$0")/../.."
dir=experiments/2026-12-25-qwen-15tps
tools=experiments/2026-12-25-qwen-10tps
build=build/qwen-15tps
mkdir -p "$build"
go build -buildvcs=false -o "$build/compare" "$tools/compare.go"
check=-strict
if [[ ${1:-} == --ids ]]; then check=-ids; shift; fi
if [[ $# == 0 ]]; then set -- trio twin issue three six cross twin-cross overlap ff1 ff2 ff3; fi
printf '%-18s %5s %8s %9s %8s %8s %8s %8s %8s %8s %8s %8s %8s %5s %5s %5s\n' test count tok/s first_s ms/tok qkv attn out ff down head misc peak_C ids next bits
for name in "$@"; do
    for set in pair prior;do
        "$build/compare" "$check" "$dir/trio-$set.log" "$dir/$name-$set.log" > "$build/$name-$set.txt"
    done
    awk -v test="$name" '/^STATS /{
        delete x
        for(i=2;i<=NF;i++){split($i,a,"=");x[a[1]]=a[2]+0;all[a[1]]+=a[2]+0}
        if(x["flags"]||x["boost_error"]||x["tokens"]<2||x["v3d"]<299995000||x["v3d"]>300005000) exit 2
        if(x["temp_mc"]>peak)peak=x["temp_mc"]
        q++
    }END{
        n=all["tokens"]-q;us=all["decode_us"]
        if(q!=5||n!=263||!us)exit 3
        printf "%-18s %5d %8.4f %9.5f %8.3f",test,n,n*1e6/us,all["first_us"]/1e6/q,us/n/1e3
        split("qkv attn out ff down head misc",names," ")
        for (i=1;i<=7;i++)printf " %8.3f", all["d_" names[i]]/n/1e3
        printf " %8.3f",peak/1000
    }' "$dir/$name-pair.log" "$dir/$name-prior.log"
    awk '/^ complete_equal=/ {if(++i%2==1) next
        for(j=2;j<=NF;j++){split($j,a,"=");x[a[1]]+=a[2]+0}
    }END{if(i!=4 || x["selected"]!=268) exit 1
        printf " %5d %5d %5d\n",x["selected"],x["second"],x["both_bits"]
    }' "$build/$name-pair.txt" "$build/$name-prior.txt"
done

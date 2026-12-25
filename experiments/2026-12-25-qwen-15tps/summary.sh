#!/bin/bash
# Summarize all completed five-input experiments, including rejections.
# compare.go validates IDs, timestamps, USB records and board status.
set -euo pipefail
export LC_ALL=C
cd "$(dirname "$0")/../.."
src=experiments/2026-12-25-qwen-15tps
out=build/qwen-15tps
mkdir -p "$out"
go build -buildvcs=false -o "$out/compare" experiments/2026-12-25-qwen-10tps/compare.go
join_logs() {
    cat "$src/$1-pair.log" "$src/$1-prior.log" > "$out/$1-5.log"
}
join_logs trio
printf '%-14s %5s %9s %6s %7s %6s %6s %6s %9s %9s %9s %9s %9s %9s %9s\n' \
    name n decode equal common top1 top2 bits min max first_s overall host peak_C verified
for file in "$src"/*-prior.log; do
    name=${file##*/}
    name=${name%-prior.log}
    if [[ "$name" != trio ]]; then join_logs "$name"; fi
    "$out/compare" -target 15 "$out/trio-5.log" "$out/$name-5.log" |
    awk -v name="$name" '
        /^ input[0-9]/ {
            if (++n>5) {
                if (n==6 || $5<lo) lo=$5
                if (n==6 || $5>hi) hi=$5
            }
        }
        /^ n=|^ complete_equal=/ {
            for(i=1;i<=NF;i++) {split($i,a,"="); data[a[1]]=a[2]}
            if ($1 ~ /^n=/ && ++rows==1 && data["n"]!=263) exit 1
        }
        END{
            if(n!=10 || rows!=2 || data["complete_equal"]!~/^[0-5]\/5$/ || data["n"]<=0 || data["decode"]<=0) exit 1
            printf "%-14s %5d %9.5f %6s %7d %6d %6d %6d %9.5f %9.5f %9.4f %9.5f %9.5f %9.3f %9s\n",
                name,data["n"],data["decode"],data["complete_equal"],data["compared_on_same_prefix"],
                data["selected"],data["second"],data["both_bits"],lo,hi,data["mean_first"]+0,
                data["overall"],data["host"],data["peak_temp"]+0,data["verified"]
        }'
done

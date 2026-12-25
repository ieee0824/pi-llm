#!/bin/bash
# Same timing contract as verify.sh. The initial script is kept byte for
# byte as part of the frozen second round. Operates on RAM only.
set -euo pipefail
cd "$(dirname "$0")/../.."
d=experiments/2026-12-25-qwen-10tps
out=${1:?provide a new log directory}
mkdir -p "$out"
variants=(base search trio recall trio-recall)
logs=()
for k in "${variants[@]}"; do
    log="$out/$k-confirm3.log"
    if [[ -e $log ]]; then echo "Refusing to replace $log" >&2; exit 1; fi
    logs+=("$log")
done
for i in "${!variants[@]}"; do
    tag=${variants[i]}
    w=build/qwen
    if [[ $tag != base ]]; then w=$w-$tag; fi
    {
        ./build/pillm dev run --if-changed "$w/boot/kernel.img"
        awk '{s[NR-1]=$0} END {if(NR!=4) exit 1; for(i=0;i<3;i++)for(j=0;j<4;j++)print s[(i+j)%4]}' "$d/holdout3.txt" |
            ./build/pillm dev chat --qwen --keep-open --trace --length 48
    } > "${logs[i]}" 2>&1
    go run "$d/compare.go" -confirm "${logs[0]}" "${logs[i]}" | tail -4
done
go run "$d/compare.go" -confirm "${logs[@]}"

#!/bin/bash
# Requires an idle Pi with the QW41 C model resident. Only replace RAM
# firmware, never the SD or the model. Run from the repository root.
set -euo pipefail
cd "$(dirname "$0")/../.."
d=experiments/2026-12-25-qwen-10tps
out=${1:?provide an empty output directory}
mkdir -p "$out"
case "${2:-first}" in
    first) variants=(base strict full speed); prompts=holdout; suffix=confirm ;;
    search) variants=(base speed search); prompts=holdout2; suffix=confirm2 ;;
    *) echo "usage: $0 /path/to/new/logs [first|search]" >&2; exit 2 ;;
esac
logs=()
for variant in "${variants[@]}"; do
    log="$out/$variant-$suffix.log"
    logs+=("$log")
    if [[ -e $log ]]; then echo "Refusing to replace $log" >&2; exit 1; fi
    w=build/qwen
    if [[ $variant != base ]]; then w=$w-$variant; fi
    {
        ./build/pillm dev run --if-changed "$w/boot/kernel.img"
        awk '{s[NR-1]=$0} END {if(NR!=4) exit 1; for(i=0;i<3;i++)for(j=0;j<4;j++)print s[(i+j)%4]}' "$d/$prompts.txt" |
            ./build/pillm dev chat --qwen --keep-open --trace --length 48
    } >"$log" 2>&1
    go run "$d/compare.go" -confirm "${logs[0]}" "$log" | tail -2
done
go run "$d/compare.go" -confirm "${logs[@]}"

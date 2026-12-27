#!/bin/bash
# Requires the large QW41 already active, with the NUC waiting to reconnect.
set -euo pipefail
exp=experiments/2026-12-27-nuc-shared-instructions
log=${1:?provide a new directory}
mkdir -p "$log"
cli=(./build/pillm nuc listen --addr 10.0.2.100:24041 --ram --trace --timing --timeout 8m
     --kernel pi-avx2-mp --reuse --code)
rules=$(python3 -B "$exp/position.py" instruction)
python3 -B "$exp/position.py" plan > "$log/plan"
while read -r name; do
    echo "START $name $(date '+%T')"
    test ! -e "$log/$name.trace"
    python3 -B "$exp/position.py" commands --name "$name" > "$log/$name.in"
    cmd=("${cli[@]}")
    if [[ $name == *-front-* ]]; then cmd+=(--instructions "$rules"); fi
    "${cmd[@]}" < "$log/$name.in" > "$log/$name.out" 2> "$log/$name.trace" || {
        tail -10 "$log/$name.trace" >&2
        exit 1
    }
    grep -v '^PROGRESS ' "$log/$name.trace" > "$log/$name.log"
    python3 -B "$exp/position.py" audit --path "$log" --name "$name" > "$log/$name.txt"
    tail -3 "$log/$name.txt"
done < "$log/plan"
python3 -B "$exp/position.py" audit --path "$log" > "$log/results.txt"
tail -6 "$log/results.txt"
date

#!/bin/bash
# Run from the repository root with the 1.5B QW41 model already in the NUC.
# The NUC initiates each connection. No writes to the NUC's storage.
set -euo pipefail
exp=experiments/2026-12-27-nuc-coder-balance
log=${1:?provide an empty run directory}
mkdir -p "$log"
cli=(./build/pillm nuc listen --addr 10.0.2.100:24041 --ram --trace --timing --timeout 8m)
capture() {
    local name=$1
    shift
    test ! -e "$log/$name.trace"
    echo "START $name $(date '+%T')"
    "${cli[@]}" "$@" < "$log/$name.in" > "$log/$name.out" 2> "$log/$name.trace" || {
        tail -12 "$log/$name.trace" >&2
        return 1
    }
    grep -q 'DETACHED$' "$log/$name.trace"
    if grep -q 'ERROR ' "$log/$name.trace"; then
        echo "Unexpected NUC error in $name" >&2
        return 1
    fi
    # The client checks all progress messages. Keep all scores and timing.
    grep -v '^PROGRESS ' "$log/$name.trace" > "$log/$name.log"
}
switch_image() {
    local name=$1 expected=$2 path=${3:-}
    if [[ -n $path ]]; then
        printf '%s\n' '/kernel pi-avx2-mp' '/status' '/detach' > "$log/$name.in"
        capture "$name" --model "$path" --kernel tile
    else
        printf '%s\n' '/swap' '/kernel pi-avx2-mp' '/status' '/detach' > "$log/$name.in"
        capture "$name"
    fi
    grep -Fq "NUC MODEL $expected pi-avx2-mp" "$log/$name.trace"
    grep -E '^NUC loaded|^NUC kernel|^NUC MODEL' "$log/$name.trace" | tail -4
}
run_group() {
    local model=$1 stage=$2 mode=$3 run=$4
    local name="$model-$stage-$mode-$run"
    local options=(--length 128)
    if [[ $mode == B ]]; then options=(--code); fi
    python3 -B "$exp/board.py" commands "$@" > "$log/$name.in"
    capture "$name" --kernel pi-avx2-mp --reuse "${options[@]}"
    python3 -B "$exp/board.py" audit "$@" "$log/$name.log" > "$log/$name.txt"
    tail -2 "$log/$name.txt"
}
python3 -B "$exp/board.py" list > "$log/plan"
large='QW41 965310528 100689bc'
small='QW41 309012032 be34a60c'
compact='QW4B 868837440 27c86bbd'
resume=${2:-}
while read -r model stage mode run; do
    if [[ -n $resume ]]; then
        [[ $resume == "$model-$stage-$mode-$run" ]] || continue
        resume=""
    fi
    if [[ $stage-$mode-$run == dev-plain-1 ]]; then
        case "$model" in
            small) switch_image load-small "$small" build/qwen/boot/model.sfm ;;
            compact)
                switch_image back-large "$large"
                switch_image load-compact "$compact" build/nuc/qwen-1.5b/compact.sfm ;;
        esac
    fi
    run_group "$model" "$stage" "$mode" "$run"
done < "$log/plan"
test -z "$resume"
switch_image restore-large "$large"
date

#!/bin/bash
# Run the same ten development requests with one active connection at a time.
# Skip only runs already checked successfully in this directory.
set -euo pipefail
exp=experiments/2026-12-27-nuc-15-exact
dir=${1:?empty directory or a partial development run}
expected=${2:?JSON from old.log}
shift 2
function measure_nuc_candidate() {
    local label=$1 kernel=$2 draft=${3:-} order=forward
    if [[ $label == *-R ]]; then order=reverse; fi
    if [[ -e "$dir/$label.json" ]]; then
        local opts=(--kernel "$kernel")
        if [[ -n $draft ]]; then opts+=(--draft "$draft"); fi
        if [[ $order == reverse ]]; then opts+=(--reverse); fi
        python3 -B "$exp/audit.py" audit dev "${opts[@]}" \
          --path "$dir/$label.log" --reference "$expected"
    else
        bash "$exp/run.sh" "$dir" dev "$label" "$kernel" "$draft" "$order" "$expected"
    fi
}
# With no labels run the initial screen. Add -R for reversed prompt order.
if [[ $# == 0 ]]; then
    set -- A B S C D8 D4 E4-3-55 E8-3-55 E8-7-55 E4-7-55
fi
for label in "$@"; do
    key=${label%-R}
    case "$key" in
        A) measure_nuc_candidate "$label" pi-avx2-mp ;;
        B) measure_nuc_candidate "$label" pi-fused-avx2-mp ;;
        S) measure_nuc_candidate "$label" pi-stream-avx2-mp ;;
        C) measure_nuc_candidate "$label" pi-block-avx2-mp ;;
        D8) measure_nuc_candidate "$label" pi-block-copy-avx2-mp ;;
        D4) measure_nuc_candidate "$label" pi-copy-avx2-mp ;;
        *)
            [[ $key =~ ^E(4|8)-([1-7])-([1-9][0-9]?|100)$ ]] || exit 2
            k=pi-guide-avx2-mp
            if [[ ${BASH_REMATCH[1]} == 8 ]]; then k=pi-block-guide-avx2-mp; fi
            measure_nuc_candidate "$label" "$k" "${BASH_REMATCH[2]}:${BASH_REMATCH[3]}"
            ;;
    esac
done

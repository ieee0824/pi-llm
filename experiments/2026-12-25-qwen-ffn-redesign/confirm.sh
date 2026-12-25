#!/bin/bash
# CPU traces first, then replay the same QW41 projections on the VC4 interpreter.
# Nothing in this check opens a serial port.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-25-qwen-ffn-redesign
out=build/qwen-ffn-redesign
candidate=${FFN_CANDIDATE:-qwen-trio-ffn}
case "$candidate" in
    edge-ahead) schedule=ahead ;;
    edge-vfp-octave2|qwen-trio-ffn) schedule=octave ;;
    edge-vfp-span2|suf3-edge-vfp-span2|qwen-trio-ffn-span) schedule=span ;;
    *) echo "unsupported FFN_CANDIDATE" >&2; exit 2 ;;
esac
if [[ $# == 0 ]]; then
    for name in read2 "$candidate"; do bash "$p/sim.sh" "$name" --confirm; done
elif [[ $# != 1 || $1 != --from-reference ]]; then
    echo "usage: $0 [--from-reference]" >&2
    exit 2
fi
export FFN_RTZ=yes
for c in 1 2 3; do
    export FFN_CONFIRM=$c
    bash "$p/inputs.sh"
    FFN_COMPARE="$schedule" bash "$p/replay.sh" --full > "$out/confirm-$c-$schedule.log"
    cmp "$p/$schedule.tsv" "$out/confirm-$c-all-rtz-$schedule.tsv"
    if [[ $schedule == span ]]; then
        FFN_LAYOUT=yes FFN_WIDE=yes bash "$p/replay.sh" > "$out/confirm-$c-wide.log"
        # The last four AUDIT rows compare an alternative order of
        # operations and depend on x. Compare the exact prefill records
        # here, and every tail result using the independent EDGE trace.
        cmp <(grep '^prefill' "$p/wide-layout.tsv") \
            <(grep '^prefill' "$out/layout-confirm-$c-quick-rtz-wide.tsv")
        cmp "$p/edge.tsv" "$out/edge-confirm-$c-quick-rtz-wide.tsv"
    else
        FFN_LAYOUT=yes bash "$p/replay.sh" > "$out/confirm-$c-edge.log"
        cmp "$p/edge.tsv" "$out/edge-confirm-$c-quick-rtz.tsv"
    fi
    echo "VC4 replay matched main and edge for confirmation $c"
done
cmp "$out/read2/confirm-tokens.txt" "$out/$candidate/confirm-tokens.txt"

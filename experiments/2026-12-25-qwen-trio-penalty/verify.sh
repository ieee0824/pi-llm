#!/bin/bash
# Offline replay. No serial port, SD, model or network access.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-25-qwen-trio-penalty
out=build/qwen-trio-penalty/tables
args=()
if [[ $# == 2 && $1 == --tokenizer ]]; then
    args=(--tokenizer "$2")
elif [[ $# != 0 ]]; then
    echo "usage: bash $p/verify.sh [--tokenizer DIR]" >&2
    exit 2
fi
go test -buildvcs=false -count=1 "./$p"
go vet -buildvcs=false "./$p"
go run -buildvcs=false "./$p" -out "$out" ${args[@]+"${args[@]}"}
for t in summary questions segments diagnostics; do
    cmp "$p/$t.tsv" "$out/$t.tsv"
done
echo "Traces and tables OK. See $out/report.html."

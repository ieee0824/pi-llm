#!/bin/bash
# Reuse the trace parser, EOS semantics and loop definition from the
# repeat-penalty study. Check the optional GPU banner before parsing warm-ups.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
t=experiments/2026-12-25-qwen-trio-penalty
b=build/qwen-goal
a=$b/analysis
mkdir -p "$a"
sed -e '/^type group struct/,$d' -e '/"flag"/d' -e '/"path\/filepath"/d' \
    -e 's/strings.TrimSuffix(readFile(path),/strings.TrimSuffix(checkedTrace(path),/' "$t/report.go" > "$a/trace.go"
test "$(grep -c 'checkedTrace(path)' "$a/trace.go")" -eq 1
grep -q '^func loop(' "$a/trace.go"
files=("$a/trace.go")
for file in "$p"/analysis/*.go; do
    cp "$file" "$a/"
    files+=("$a/${file##*/}")
done
runfiles=()
for file in "${files[@]}"; do
    if [[ $file != *_test.go ]]; then runfiles+=("$file"); fi
done
go test -buildvcs=false -count=1 "${files[@]}"
go vet -buildvcs=false "${files[@]}"
go build -buildvcs=false -o "$b/measure" "${runfiles[@]}"
if (( $# )); then exec "$b/measure" "$@"; fi

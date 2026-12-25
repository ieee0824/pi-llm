#!/bin/bash
# Supply the original simulator with one trace hook in a temporary copy.
# program() resolves ../../../ja/sarashina relative to the test directory.
set -euo pipefail
cd "$(dirname "$0")/../.."
src=experiments/2026-12-23-sarashina-q4-gpu/qpu
here=experiments/2026-12-25-qwen-end-to-end
dest=build/qwen-end-to-end
mkdir -p "$dest"
tmp=$(mktemp -d "$dest/.issue.XXXXXX")
sed '/l, h := code\[pc\].lo, code\[pc\].hi/a\
        tally(l, h)
' "$src/kernel_test.go" > "$tmp/kernel_test.go"
test "$(grep -c 'tally(l, h)' "$tmp/kernel_test.go")" = 1
cp "$here/issue_test.go" "$tmp/"
go test -buildvcs=false -count=1 -v -run '^TestIssuedALU$' "$tmp/kernel_test.go" "$tmp/issue_test.go" | tee "$tmp/result.log"
awk '/^ISSUE\t/{sub(/^ISSUE\t/,""); print}' "$tmp/result.log" > "$tmp/issue.tsv"
test "$(wc -l < "$tmp/issue.tsv")" -eq 22
cp "$tmp/issue.tsv" "$dest/issue.tsv"

#!/bin/bash
# Offline validation. No models or devices are required.
set -euo pipefail
cd "$(dirname "$0")/../.."
here=experiments/2026-12-25-qwen-end-to-end
bash "$here/issue.sh"
cmp build/qwen-end-to-end/issue.tsv "$here/results/issue.tsv"
go test -buildvcs=false -count=1 -cover "./$here"
go vet -buildvcs=false "./$here"

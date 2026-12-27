#!/bin/bash
# From the repo root. Check the frozen input splits using the host tokenizer.
# This does not start a guest or contact a NUC.
set -euo pipefail
exp=experiments/2026-12-27-nuc-15-exact
dir=${1:?work directory}
mkdir -p "$dir"
tokens=(go run -p 1 -buildvcs=false experiments/2026-12-27-nuc-coder-balance/tokens.go)
audit=(python3 -B "$exp/audit.py")
shasum -a 256 -c - <<HASHES
ed6fe4a3343732af199eba7d137e9d2569a8065f8046c695b65cf907f5456820  $exp/dev.txt
486a9334fff082cf0f63bab1fe260a18e2505121b99a0e8974e4f9dc26129ff3  $exp/confirm.txt
1d9fb414e42251354086a9ba38b0a81bbf831fdb038b1747138f6fe7adaf0cda  experiments/2026-12-26-qwen-15tps-plan/heldout.txt
5bdc0a68cdf35d8e646ef27036a9e0704dc28f743d400610ac140a48d1efd624  $exp/guide.bin
5d985d5608af4dbba80b86d3b1a0afa4c457b1c4833257065542d89575483d42  $exp/old.log
HASHES
if [[ -n ${2:-} ]]; then
    echo "c57e0a285e6c1d79b108df6a01db1dd9810204a3e50df8c4cf9b6546ed39ad85  $2" | shasum -a 256 -c -
    "${audit[@]}" questions --path "$2" > "$dir/questions.json"
else
    "${audit[@]}" questions > "$dir/questions.json"
fi
"${tokens[@]}" < "$dir/questions.json" | "${audit[@]}" inputs | cmp - "$exp/inputs.json"
"${audit[@]}" questions general | "${tokens[@]}" | cmp - "$exp/general.ids.json"
python3 -B "$exp/test_audit.py"
python3 -B "$exp/check_vm.py"
cp "$exp/old.log" "$dir/old.log"
"${audit[@]}" audit dev --path "$dir/old.log"

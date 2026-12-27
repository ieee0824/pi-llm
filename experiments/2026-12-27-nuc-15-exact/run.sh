#!/bin/bash
# One run from the repo root. The NUC must hold the 1.5B QW41 in RAM.
set -euo pipefail
exp=experiments/2026-12-27-nuc-15-exact
dir=${1:?run directory}
phase=${2:?dev, confirm, general or legacy}
tag=${3:?unique label}
kernel=${4:?kernel name}
draft=${5:-}
order=${6:-forward}
ref=${7:-}
mkdir -p "$dir"
base="$dir/$tag"
prompt_opts=(--ram --code --reuse)
case "$phase" in
  dev|legacy) limit=128 ;;
  confirm) limit=192 ;;
  general) limit=256; prompt_opts=(--ram) ;;
  *) exit 2 ;;
esac
audit=(python3 -B "$exp/audit.py")
args=("$phase")
if [[ $order == reverse ]]; then
  args+=(--reverse)
else
  [[ $order == forward ]]
fi
for ext in in trace out log json; do test ! -e "$base.$ext"; done
"${audit[@]}" commands "${args[@]}" > "$base.in"
params=(--kernel "$kernel")
if [[ -n $draft ]]; then params+=(--draft "$draft"); fi
echo "START $(date '+%T') $phase $tag $kernel $draft $order"
./build/pillm nuc listen --addr 10.0.2.100:24041 "${prompt_opts[@]}" --length "$limit" \
  --timing --trace --timeout 6m "${params[@]}" \
  < "$base.in" > "$base.out" 2> "$base.trace" || {
    tail -10 "$base.trace" >&2
    exit 1
}
# ask() checks each progress line before admitting a token.
grep -v '^PROGRESS ' "$base.trace" > "$base.log"
if [[ -n $ref ]]; then args+=(--reference "$ref"); fi
"${audit[@]}" audit "${args[@]}" --path "$base.log" "${params[@]}"

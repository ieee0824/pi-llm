#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
b=${1:?isolated build directory}
[[ "$b" =~ ^build/ffn-isolated\.[a-zA-Z0-9]+$ ]]
p=experiments/2026-12-26-qwen-15tps-plan
for k in 1.00 1.20; do
  sed -e 's|^cd .*dirname.*|:|' -e "s|build/qwen-goal|$b|g" -e "s/for k in 1.00 1.20/for k in $k/" "$p/sim.sh" > "$b/control-$k.sh"
  bash "$b/control-$k.sh" control &
  if [[ $k == 1.00 ]]; then first=$!; else second=$!; fi
done
wait "$first"
wait "$second"

#!/bin/bash
# Cross the same two kernels with question order. Use the preregistered
# primary metric after selecting a candidate only on the development set.
set -euo pipefail
exp=experiments/2026-12-27-nuc-15-exact
dir=${1:?directory for raw runs}
winner=${2:?chosen kernel}
draft=${3:-}
stage=${4:-confirm}
[[ $stage == confirm || $stage == general || $stage == legacy ]]
run=(bash "$exp/run.sh" "$dir" "$stage")
"${run[@]}" A1 pi-avx2-mp
"${run[@]}" W1 "$winner" "$draft" forward "$dir/A1.json"
"${run[@]}" W2 "$winner" "$draft" reverse "$dir/A1.json"
"${run[@]}" A2 pi-avx2-mp "" reverse "$dir/A1.json"
python3 -B "$exp/report.py" --confirm "$dir" --stage "$stage" --winner "$winner" --draft "$draft"

#!/bin/bash
# Original training order, then Python. Explicit output path, no overwriting.
set -euo pipefail
cd "$(dirname "$0")/../.."
eo=experiments/2026-12-29-nuc-3b-python-guide
eq=experiments/2026-12-29-nuc-3b-depth
work=build/nuc/3b-body-pair/depth
: "${NUC_STEP_HEADS:?}" "${NUC_PYTRAIN:?}"
test -f "$NUC_PYTRAIN/records.bin"
test "$(shasum -a 256 "$NUC_PYTRAIN/records.bin" |cut -d ' ' -f 1)" = "$(sed -n 's/^teacher_sha256=//p' "${eo}/teacher.log")"
test "$(shasum -a 256 "$NUC_PYTRAIN/ids.json" |cut -d ' ' -f 1)" = "$(sed -n 's/^ids_sha256=//p' "${eo}/teacher.log")"
test "$(shasum -a 256 "$NUC_STEP_HEADS/records.bin" | cut -d ' ' -f 1)" = f8e997886aba7b56751c4426ca3d1b59b64b64b3005abe51a12a7581329b5364
export GOMAXPROCS=2 VECLIB_MAXIMUM_THREADS=1

export GOPROXY=off
bash experiments/2026-12-28-nuc-3b-multistep/build.sh
mkdir -p "$work"
for mode in dep2 dep3; do
    test ! -e "$work/$mode.bin"
    build/nuc/multistep/trainer/fit "$NUC_STEP_HEADS" "$mode" "$NUC_PYTRAIN" "$work" 2>&1 | tee "$eq/fit-$mode.log"
done

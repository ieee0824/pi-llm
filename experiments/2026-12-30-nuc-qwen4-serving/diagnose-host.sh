#!/bin/bash
# Rebuild the independent host evidence after the strict comparison stops.
# Does not contact the NUC. Use a fresh output directory for each run.
set -euo pipefail
cd "$(dirname "$0")/../.."
root=${1:?directory containing the comparison and the base 1 control}
case_id=${3:-intervals}
case "$case_id" in
    intervals) pos=115 ;;
    platform) pos=136 ;;
    *) echo "unexpected comparison" >&2; exit 2 ;;
esac
ref=${2:?fixed reference binary}
v=experiments/2026-12-30-nuc-qwen4-serving
z=experiments/2026-12-30-nuc-qwen4-combined
d="$root/diagnose"
unset Q4_TRACE_ROUTES
: "${Q4_CACHE:?verified Cache model directory}" "${NUC_Q4_LIBM:?math profile}" "${SARA_ASSETS:?build assets}"
test "$(shasum -a 256 "$NUC_Q4_LIBM" | cut -d' ' -f1)" = 38ebeb1c5ab42c20ec9066e7c51760a6c474b0cb509c0eb80f79457d6805b9fc
test ! -e "$d/all.f32" && test ! -e "$d/rust.f32" || exit 1
python3 -I -B - "$v" "$root" "$case_id" "$z" <<'PY'
import sys
sys.path.insert(0, sys.argv[1])
from diagnose import Path, verify_control
folder = Path(sys.argv[2])
if sys.argv[3] == "platform":
    sys.path.insert(0, sys.argv[4])
    import platform_control
    _, _, row, _ = platform_control.replay(folder, raw=True)
else:
    row = verify_control(folder, raw=True)
with (folder / "diagnose" / "ids.txt").open("x") as f:
    print(*row["input"], file=f)
PY
"$ref" "$Q4_CACHE/Qwen4-35B-A3B-Q4_K_M-00001-of-00003.gguf" run-all 128 "$d/all.f32" \
    < "$d/ids.txt" > "$d/mac.txt" 2> "$d/mac.log"
cargo +nightly-2026-02-12 build --locked --release -j1 --example qwen4-host \
    --manifest-path nuc/Cargo.toml --features qwen4 --target-dir "$d/host"
Q4_TRACE_POS="$pos" Q4_ALL_SCORES=1 "$d/host/release/examples/qwen4-host" 128 \
    "$d/rust.f32" "$d/rust.bin" < "$d/ids.txt" > "$d/rust.txt" 2> "$d/rust.log"
bash "$v/trace-position.sh" "$d" "$case_id"
bash "$v/verify-head.sh" "$d" "$case_id" > "$d/head.json"
if [[ $case_id == platform ]]; then
    python3 -I -B "$z/platform_evidence.py" "$root" --record
else
    python3 -I -B "$v/drift.py" "$root" --record
fi

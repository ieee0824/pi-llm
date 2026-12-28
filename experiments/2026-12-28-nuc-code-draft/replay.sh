#!/bin/bash
# Run from this checkout with NUC_STEP_HEADS set to the original four-head directory.
# Only the host test executable needs a model. The NUC is not contacted.
set -euo pipefail
cd "$(dirname "$0")/../.."
: "${NUC_STEP_HEADS:?set the absolute path to the multistep heads}"
dir=experiments/2026-12-28-nuc-3b-code
out=${1:-build/nuc/code-draft/host}
mkdir -p "$(dirname "$out")"
mkdir "$out"
out=$(cd "$out" && pwd)
export CARGO_PROFILE_RELEASE_PANIC=unwind CARGO_BUILD_JOBS=1
export SARA_ASSETS="$PWD/build/qwen/assets" NUC_GUIDE3="$PWD/build/nuc/coder3b/train/guide.bin"
export NUC_CODER3="$PWD/build/nuc/qwen-3b/boot/model.sfm"
export NUC_DEV_TRACE="$PWD/$dir/board/coding/1-zswap-3-40-dep-80-70-70-soft-wide.log"
export NUC_DEV_FEATURES="$out/hidden.bin" NUC_CHOICES="$out/choices.log"
test -r "$NUC_DEV_TRACE"
test -r "$NUC_CODER3"
test -r "$NUC_GUIDE3"
for head in ind2 ind3 dep2 dep3; do test -r "$NUC_STEP_HEADS/$head.bin"; done
run_coder_replay_test() {
  cargo +nightly-2026-02-12 test --locked --release --lib -Zbuild-std \
    --target x86_64-apple-darwin --manifest-path nuc/Cargo.toml --target-dir build/nuc/x86-test \
    "$1" -- --ignored --exact --test-threads=1 --nocapture
}
run_coder_replay_test host::replay3::decisions > "$out/replay.log" 2>&1 || { tail -15 "$out/replay.log"; exit 1; }
sed -n '/REPLAY BEGIN/,/REPLAY END/{s/.*REPLAY BEGIN/REPLAY BEGIN/;p;}' "$out/replay.log" > "$NUC_CHOICES"
grep '^REPLAY END 8 ' "$NUC_CHOICES"
(cd "$out" && shasum -a 256 hidden.bin)
run_coder_replay_test host::multistep::predict > "$out/predict.log" 2>&1 || { tail -15 "$out/predict.log"; exit 1; }
sed -n '/DRAFTS BEGIN/,/DRAFTS END/{s/.*DRAFTS BEGIN/DRAFTS BEGIN/;p;}' "$out/predict.log" > "$out/drafts.log"
grep '^DRAFTS END ' "$out/drafts.log"

#!/bin/bash
# No network or generation. QW41, already-verified old states and committed IDs.
set -euo pipefail
cd "$(dirname "$0")/../.."
d=experiments/2026-12-29-nuc-3b-depth
b=build/nuc/3b-body-pair/depth
export CARGO_PROFILE_RELEASE_PANIC=unwind CARGO_BUILD_JOBS=1
: "${NUC_CODER3:?}" "${NUC_GUIDE3:?}" "${NUC_STEP_HEADS:?}"
export SARA_ASSETS="$PWD/build/qwen/assets"
mkdir -p "$d/options"
base="$NUC_STEP_HEADS"
export NUC_TEST_GUIDE="$PWD/build/nuc/3b-body-pair/python-guide/mix.bin"
for mode in no on nn; do
    export NUC_STEP_HEADS="$PWD/$b/$mode"
    mkdir -p "$NUC_STEP_HEADS"
    for layer in ind2 ind3 dep2 dep3;do
        dir="$base"
        case "$mode/$layer" in
            no/dep2|on/dep3|nn/dep[23]) dir="$PWD/$b" ;;
        esac
        test -s "$dir/$layer.bin"
        cp "$dir/$layer.bin" "$NUC_STEP_HEADS/$layer.bin"
    done
    for suite in coding policy; do
        if [[ "$suite" == coding ]]; then
            export NUC_CHOICES="$PWD/experiments/2026-12-28-nuc-code-draft/choices.log"
            export NUC_DEV_FEATURES="$PWD/build/nuc/code-draft/host/hidden.bin"
            count=719
        else
            export NUC_CHOICES="$PWD/experiments/2026-12-28-nuc-3b-25/choices.log"
            export NUC_DEV_FEATURES="$PWD/build/nuc/multistep/dev.bin"
            count=717
        fi
        file="$b/$mode-$suite.log"
        dest="$d/options/$mode-$suite.log"
        cargo +nightly-2026-02-12 test --offline --locked --release --lib -j1 -Zbuild-std \
            --target x86_64-apple-darwin --manifest-path nuc/Cargo.toml --target-dir build/nuc/x86-test \
            host::multistep::alternative -- --ignored --exact --test-threads=1 --nocapture \
            > "$file" 2>&1 || { tail -18 "$file";exit 1; }
        sed -n '/DRAFTS BEGIN/,/DRAFTS END/{s/.*DRAFTS BEGIN/DRAFTS BEGIN/;p;}' "$file" >"$dest"
        grep -qx "DRAFTS END $count" "$dest"
        echo "$mode $suite $count OK"
    done
done

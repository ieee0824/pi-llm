#!/bin/sh
# From the repo root. Output is confined to build/nuc/igpu; no USB writes.
set -eu
if [ "$#" -ne 1 ]; then
    echo "Usage: sh nuc/gpu/ram/prepare.sh STAGE_NAME" >&2
    exit 2
fi
case "$1" in
    ""|*[!A-Za-z0-9_-]*) echo "Invalid stage name" >&2; exit 2 ;;
esac
base=nuc/gpu/ram
work=build/nuc/igpu
data=experiments/2026-12-28-nuc-igpu
cpu=build/nuc/swiglu/guest/EFI/BOOT/BOOTX64.EFI
test -f "$base/debian.tsv"
test -f "$cpu"
test ! -e "$work/$1"
test ! -L "$work/$1"
test -x "$base/linux-cc.sh"
mkdir -p "$work"
export CARGO_BUILD_JOBS=1
export SARA_ASSETS="$PWD/build/qwen/assets"
export NUC_GUIDE3="$PWD/build/nuc/coder3b/train/guide.bin"
export NUC_STEP_HEADS="$PWD/build/nuc/qwen-3b/train/multistep-20261228"
export ZIG_GLOBAL_CACHE_DIR="$PWD/$work/zig-global" ZIG_LOCAL_CACHE_DIR="$PWD/$work/zig-cache"
export CARGO_TARGET_X86_64_UNKNOWN_LINUX_GNU_LINKER="$PWD/$base/linux-cc.sh"
export CARGO_TARGET_X86_64_UNKNOWN_LINUX_GNU_RUSTFLAGS="-Lnative=$PWD/$work"
test -f "$NUC_STEP_HEADS/dep3.bin"
test -f "$NUC_GUIDE3"
test -f "$SARA_ASSETS/index.rs"
sh -n "$base/init"
python3 -B "$data/cases.py"
for name in dev reserve; do
    if [ ! -f "$work/$name.bin" ]; then
        python3 -B "$data/fixture.py" "$name" "$work/$name.bin"
    fi
done
python3 -B -c 'import sys; from pathlib import Path; sys.path.insert(0,sys.argv[1]); import board; board.fixtures(Path(sys.argv[2]))' "$base" "$work"
python3 -B "$base/base.py" "$work"
cargo +nightly-2026-02-12 build --locked --offline --release -j1 \
    --manifest-path nuc/gpu/Cargo.toml -Zbuild-std=std,panic_abort \
    --target x86_64-unknown-linux-gnu --target-dir "$work/target"
cargo +nightly-2026-02-12 build --locked --offline --release -j1 \
    --manifest-path nuc/gpu/boot/Cargo.toml -Zbuild-std=core,alloc \
    -Zbuild-std-features=compiler-builtins-mem \
    --target x86_64-unknown-uefi --target-dir "$work/target"
python3 -B "$base/stage.py" "$work" "$cpu" "$work/$1"

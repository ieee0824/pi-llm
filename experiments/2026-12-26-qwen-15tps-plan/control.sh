#!/bin/bash
# Rebuild the exact pre-study control in a fresh tree. Do not replace the
# firmware selected by the usual CLI, even if the verification fails.
set -euo pipefail
cd "$(dirname "$0")/../.."
b=build/qwen-goal
ref=72bf47123e6591980cf5e09653aeb22ab6bf0c06
study=experiments/2026-12-25-qwen-10tps
mkdir -p "$b"
dir=$(mktemp -d "$b/control.XXXXXX")
echo "Control tree: $dir"
git archive "$ref" Makefile start.S cache.S link.ld '*.h' qpu/clocks.h \
    ja/sarashina ja/hundred/sd_pio.h "$study"/{assets,prepare.sh} | tar -xf - -C "$dir"
mkdir -p "$dir/build"
ln -s "$PWD/build/qwen" "$dir/build/qwen"
# -o prevents the Makefile from updating the original assets and client.
(cd "$dir" && make -o build/pillm -o build/qwen/assets/index.rs \
    MAKE="$(command -v make) -o build/qwen-trio-penalty/assets/index.rs" qwen-trio-penalty)
image="$dir/build/qwen-trio-penalty/boot/kernel.img"
echo "3ca221d677d151b4799661b774d074a028d51b2ed8021bc0bcc73d15ab958926  $image" | shasum -a 256 -c -
mkdir -p "$b/old/boot"
cp "$image" "$b/old/boot/kernel.img"
cp "$dir/build/qwen-trio-penalty/kernel.elf" "$b/old/kernel.elf"

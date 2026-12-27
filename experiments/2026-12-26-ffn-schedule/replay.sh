#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
d=experiments/2026-12-26-ffn-schedule
p=experiments/2026-12-26-qwen-15tps-plan
a=$(mktemp -d "$d/.replay.XXXXXX")
trap 'rm -rf "$a"' EXIT
cp -R ja/sarashina/src "$a/"
python3 - "$a" "$p" "$d" <<'PY'
from pathlib import Path
import sys
a, p, d = map(Path, sys.argv[1:])
ff = a/'src/qwen/ff.rs'
s = ff.read_text()
ff.write_text(s[:s.index('    // Keep the three wide panels')] + (d/'split.rs').read_text() + s[s.index('    pub(crate) fn joint_ff'):])
s = (p/'peel.rs').read_text().replace('../../ja/sarashina/src/', 'src/')
s = s[:s.index('const FIRST:')] + 'const FIRST: usize = 3072;\n' + s[s.index('// (offset'):]
s = s.replace('2 => (0, FIRST, 1)', '2 => (0, MAIN, 0)').replace('3 => (FIRST, MAIN - FIRST, 2)', '3 => (0, FIRST, 2)').replace('4 => (0, MAIN, 0)', '4 => (FIRST, MAIN - FIRST, 1)')
s = s.replace('if stage == 4', 'if stage >= 3').replace('2 => 3,\n                3 if !COPY => 4,', '3 => 4,')
(a/'replay.rs').write_text(s)
PY
b=build/qwen-goal
input=build/qwen-15tps/arm-test/gate.bin
test "$(wc -c <"$input")" -eq 28016648
export SARA_ASSETS="$PWD/$b/work/assets"
target=armv6-none-eabihf
lib=$b/work/target/$target/release
rlib() {
    local object
    object=$(llvm-ar t "$lib/libsarashina_zero.a"|awk -v name="$1-" '!matched && index($0,name)==1 {print; matched=1}')
    test -n "$object"
    printf '%s/deps/lib%s.rlib' "$lib" "${object%%.*}"
}
core=$(rlib core)
builtins=$(rlib compiler_builtins)
clang --target=arm-none-eabi -mcpu=arm1176jzf-s -mfpu=vfp -mfloat-abi=hard -DSARASHINA -c start.S -o "$a/start.o"
flags=()
for flag in shared wide plane cross overlap-ff vgate early-mul gate-run row-wide stage-ff ping peel; do
    flags+=(--cfg "feature=\"qwen-$flag\"")
done
source="$a/replay.rs"
name=split
rustc +nightly-2026-02-12 --edition 2021 --target "$target" -C target-cpu=arm1176jzf-s \
    -C opt-level=3 -C panic=abort --cfg 'feature="qwen-fast"' --cfg 'feature="qwen"' \
    "${flags[@]}" -L dependency="$lib/deps" --extern core="$core" --extern compiler_builtins="$builtins" \
    -C link-arg=-Tlink.ld -C link-arg=--defsym=__model_start=0x05000000 \
    -C link-arg="$a/start.o" "$source" -o "$a/$name.elf"
rc=0
qemu-system-arm -M raspi0 -display none -serial null -monitor none \
    -device "loader,file=$input,addr=0x08000000,force-raw=on" \
    -semihosting-config enable=on,target=native -kernel "$a/$name.elf" || rc=$?
if [[ $rc != 42 ]]; then echo "ARM failure $name rc=$rc" >&2;exit 1;fi
echo "PASS split up 720 singles, 360 pairs, 28 errors, 8 cancellations"

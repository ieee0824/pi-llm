#!/bin/bash
# Independent control built from the exact same source snapshot.
set -euo pipefail
cd "$(dirname "$0")/../.."
b=${1:?isolated build directory}
[[ "$b" =~ ^build/ffn-isolated\.[a-zA-Z0-9]+$ ]]
s="$b/ja/sarashina"
c="$b/ja/control"
test ! -e "$c"
cp -R "$s" "$c"
cp ja/sarashina/gemv4qwenspan{1,2}.inc "$c/"
python3 experiments/2026-12-26-ffn-arm/candidate.py paired ja/sarashina/src/qwen/accel.rs | cmp - "$s/src/qwen/accel.rs"
cp ja/sarashina/src/qwen/accel.rs "$c/src/qwen/"
sed "s|^src=$s$|src=$c|;s|^w=.*|w=$b/controlwork|;s|\$b/\$name|\$b/control|g" "$b/build.sh" > "$b/control.sh"
grep -q "^src=$c" "$b/control.sh"
mkdir -p "$b/controlwork/boot"
ln -s "$PWD/build/qwen/boot/model.sfm" "$b/controlwork/boot/model.sfm"
bash "$b/control.sh" base
if cmp "$b/control/boot/kernel.img" build/qwen-trio-penalty/boot/kernel.img; then
  echo "control identical"
else
  echo "different historical binary, use this matched control"
fi
cmp "$b/control/features.txt" "$b/base/features.txt"

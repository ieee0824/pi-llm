#!/bin/bash
# Isolated RAM image only. No serial, SD or firmware installation.
set -euo pipefail
cd "$(dirname "$0")/../.."
d=experiments/2026-12-26-ffn-single
p=experiments/2026-12-26-qwen-15tps-plan
b=$(mktemp -d build/ffn-isolated.XXXXXX)
echo "tree=$b"
mkdir -p "$b/ja/hundred" "$b/qpu" "$b/work/boot"
cp -R ja/sarashina "$b/ja/"
cp ja/hundred/sd_pio.h "$b/ja/hundred/"
cp qpu/*.h "$b/qpu/"
cp ./*.h "$b/"
s="$b/ja/sarashina"
python3 experiments/2026-12-26-ffn-arm/candidate.py paired ja/sarashina/src/qwen/accel.rs > "$s/src/qwen/accel.rs"
cp "$d/gemv4qwenleadbranch.inc" "$s/gemv4qwenspan1.inc"
cp experiments/2026-12-26-ffn-issue/gemv4qwenshortback.inc "$s/gemv4qwenspan2.inc"
ln -s "$PWD/build/qwen/boot/model.sfm" "$b/work/boot/model.sfm"
sed -e 's|^cd .*dirname.*|:|' -e "s|^b=build/qwen-goal|b=$b|" -e "s|^src=ja/sarashina|src=$s|" "$p/build.sh" > "$b/build.sh"
bash "$b/build.sh" base
go build -buildvcs=false -o "$b/scan" experiments/2026-12-25-qwen-ffn-redesign/image/main.go
(cd "$b" && ./scan base/boot/kernel.img span1 span2)
sed -e 's|^cd .*dirname.*|:|' -e "s|build/qwen-goal|$b|g" "$p/sim.sh" > "$b/sim.sh"
bash "$b/sim.sh" base

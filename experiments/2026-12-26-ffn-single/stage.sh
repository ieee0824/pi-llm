#!/bin/bash
# Assemble an isolated copy of the established comparison harness. Offline only.
set -euo pipefail
cd "$(dirname "$0")/../.."
d=experiments/2026-12-26-ffn-single
p=experiments/2026-12-26-qwen-15tps-plan
b=${1:?isolated build directory}
[[ "$b" =~ ^build/ffn-isolated\.[a-zA-Z0-9]+$ ]]
python3 "$d/verify.py" "$b"
mkdir -p "$b/harness/sim"
for v in base control; do
  for k in 1.00 1.20; do
    cp "$b/$v"/qemu.*/ones-"$k".log "$b/harness/sim/$v-ones-$k.log"
  done
done
# Scan both images against their own QPU sources, including attention.
sed -e 's|^cd .*dirname.*|cd "$(dirname "$0")/../../.."|' \
    -e "s|^b=build/qwen-goal|b=$b|" \
    -e 's|crc=$("$b/scan-image" "$image" "${programs\[@\]}")|if [[ "$name" == control ]]; then crc=$("$b/scan-image" "$image" "${programs[@]}"); else crc=$(cd "$b" \&\& ./scan-image "$name/boot/kernel.img" "${programs[@]}"); fi|' \
    "$p/image.sh" >"$b/harness/image.sh"
for v in base control; do
  crc=$(bash "$b/harness/image.sh" "$v")
  echo "$v CRC $crc"
  for log in "$b"/harness/sim/"$v"-ones-*.log;do grep -q "image=$crc model=be34a60c" "$log"; done
done
# Limit the staged harness to the development split. Do not execute it here.
sed -e 's|^cd .*dirname.*|cd "$(dirname "$0")/../../.."|' \
    -e "s|^b=build/qwen-goal|b=$b|" -e "s|^p=experiments/.*|p=$b/harness|" \
    -e '/^limit=256/a\
[[ $stage == dev \&\& $order == D \&\& ( $name == control || $name == base ) ]] || exit 2
' "$p/board.sh" > "$b/harness/board.sh"
bash -n "$b/harness/board.sh"

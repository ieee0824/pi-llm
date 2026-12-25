#!/bin/bash
# ARM control path and repeated requests. No GPU is present in raspi0.
set -euo pipefail
cd "$(dirname "$0")/../.."
dest=${1:?supply a new directory for the QEMU logs}
mkdir "$dest"
for k in 1.00 1.20; do
    flags=()
    if [[ $k == 1.20 ]]; then flags=(--repeat-ngram=4); fi
    ./build/pillm dev sim --qwen --trace --length 10 --repeat-penalty="$k" ${flags[@]+"${flags[@]}"} '猫を10回、区切りなしで書いて。' > "$dest/qemu-$k.log"
    ./build/pillm dev sim --qwen --trace --length 7 --repeat-penalty="$k" --repeat-ngram=4 '1111111111' > "$dest/ones-$k.log"
done
printf '%s\n' '1111111111' '1111111111' /quit |
    ./build/pillm dev sim --repeat-penalty 1.20 --qwen --repeat-ngram 4 --trace --reuse --length 7 > "$dest/reuse.log"

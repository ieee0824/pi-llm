#!/bin/bash
# From the repository root. Run only with the user's Pi on USB.
set -eu -o pipefail
z=experiments/2026-12-25-qwen-5tps
a=experiments/2026-12-24-qwen-coder-zero
case "${1:-}" in
  confirm) awk '{s[NR-1]=$0} END {if(NR!=3) exit 1; for(i=0;i<3;i++)for(j=0;j<3;j++)print s[(i+j)%3]}' "$z/holdout.txt" |
    ./build/pillm dev chat --qwen --keep-open --trace --length 48 ;;
  short) jq -r '.[1]' "$a/prompts.json" |
    ./build/pillm dev chat --qwen --keep-open --trace --length 8 ;;
  pair) { jq -r '.[1]' "$a/prompts.json"; jq -r '.[0]' "$a/extra.json"; } |
    ./build/pillm dev chat --qwen --keep-open --trace --length 64 ;;
  *) echo "usage: bash $z/bench.sh short|pair|confirm" >&2; exit 2 ;;
esac

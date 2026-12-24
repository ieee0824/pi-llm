#!/bin/bash
# Run at the pi-llm root after kv-prep. Never patch the firmware sources in place.
set -euo pipefail
r="$PWD/experiments/2026-12-24-sarashina-language-board"
d="$PWD/build/sarashina/kv2048"
tmp=$(mktemp -d "$d/matched.XXXXXXXX")
export LANG_INPUT="$r/variants.tsv" SARA_ASSETS="$d/assets"
cp -R ja/sarashina/{Cargo.toml,Cargo.lock,src} "$tmp/"
cat "$r/lens.rs" >>"$tmp/src/text.rs"
cargo test --locked --features kv-eval --manifest-path "$tmp/Cargo.toml" matched_prompt_lengths -- --nocapture > "$tmp/counts"
awk -F '\t' 'BEGIN{OFS="\t"}
  $1=="ENC" && $4=="ja" {k=$3;idx=++n[k];jp[k,idx]=$5;len[k,idx]=$2}
  $1=="ENC" && $4=="en" && !(($3 SUBSEP $2) in en) {en[$3,$2]=$5}
  END {for(i=1;i<=6;i++){for(j=1;j<=n[i];j++){
    m=len[i,j]; if ((i SUBSEP m) in en) {print i,m,jp[i,j],en[i,m]; break}
  } if(j>n[i]) {print "No match",i > "/dev/stderr";bad=1}}
  exit bad}' "$tmp/counts" > "$tmp/prompts.tsv"
cat "$tmp/prompts.tsv"
if test -f "$r/prompts.tsv"; then cmp "$r/prompts.tsv" "$tmp/prompts.tsv"; fi

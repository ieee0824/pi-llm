#!/bin/bash
# Run from the project root after building the KV comparison and running kv-prep.
set -euo pipefail
export PI_LLM_ROOT="$PWD"
d="$PWD/build/sarashina/kv2048"
r="$PWD/experiments/2026-12-23-sarashina-language-rate"
test -d "$1/cmd/mix" && test -f "$1/cmd/mix/japanese.go" || exit 2
tmp=$(mktemp -d "$d/bilingual.XXXXXXXX")
export RATE_TSV="$tmp/rate.tsv" SARA_ASSETS="$d/assets"
cp "$r/rate_test.go" "$1/cmd/mix/"
(cd "$1" && go test -tags sarafm -buildvcs=false -p 1 -count=1 -run '^TestLanguageRate$' ./cmd/mix)
cp -R ja/sarashina/{Cargo.toml,Cargo.lock,src} "$tmp/"
cat "$r/check.rs" >> "$tmp/src/text.rs"
cargo test --locked --features kv-eval --manifest-path "$tmp/Cargo.toml" bilingual_token_ids
if [[ -f "$r/rate.tsv" ]]; then cmp "$r/rate.tsv" "$RATE_TSV"; fi
echo "$RATE_TSV"

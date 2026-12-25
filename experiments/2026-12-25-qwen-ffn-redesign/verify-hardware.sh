#!/bin/bash
# Offline verifier. No USB, model, emulator or assembler required.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-25-qwen-ffn-redesign
root=${1:-$p/device}
out=${2:-build/qwen-ffn-redesign/check}
export LC_ALL=C
bash "$p/report.sh" "$root" "$out"
go run -buildvcs=false "./$p/budget" -prices "$root/price-suf3-edge-vfp-span2" > "$out/prices.tsv"
go run -buildvcs=false "./$p/budget" -oracle "$root/price-suf3-edge-vfp-span2" > "$out/oracle.tsv"
head -1 "$out/development.tsv" > "$out/heldout.tsv"
head -1 "$out/development.tsv" > "$out/rotations.tsv"
head -1 "$out/development.tsv" > "$out/long.tsv"
head -1 "$out/per-question.tsv" > "$out/heldout-questions.tsv"
# Reject a changed RAM image even if the generated text looks the same.
firmware() {
    local dir=$1 file
    case $2 in
        base) variant=prior-read2; crc=702fbcd6 ;;
        trio) variant=prior-trio; crc=b6aa8a4d ;;
        ffn) variant=qwen-trio-ffn; crc=cc44712a ;;
        best) variant=qwen-trio-ffn-span; crc=5e665404 ;;
        *) exit 2 ;;
    esac
    grep -Fxq "variant=$variant crc=$crc" "$dir/image.txt"
    for file in current after; do
        grep -q "^source=ram image_crc=$crc model_bytes=309012032 model_crc=be34a60c valid=true phase=idle " "$dir/$file.log"
        grep -q '^model=Qwen2.5-Coder-0.5B-Instruct context=4096 kv=BF16 ' "$dir/$file.log"
        grep -q '^mode=Y .*layout=qw41' "$dir/$file.log"
    done
    grep -q '^mode=Y gpu_checked=true ' "$dir/after.log"
}
for what in base best ffn trio; do
    combined="$out/traces/confirm-$what.log"
    : > "$combined"
    for i in 1 2 3; do
        dir="$root/round$i-$what"
        firmware "$dir" "$what"
        "$out/compare" "$dir/short.log" > /dev/null
        cat "$dir/confirm.log" >> "$combined"
        awk -v name="$what-$i" -v crc="$crc" -v want=4 -f "$p/measure.awk" "$dir/confirm.log" >> "$out/rotations.tsv"
    done
    check=(-strict)
    # The previously published trio uses a different accumulation order.
    # Report any differences to it without hiding the primary comparison.
    if [[ $what == trio ]]; then check=(); fi
    "$out/compare" -confirm -target 15 ${check[@]+"${check[@]}"} "$out/traces/confirm-base.log" "$combined" > "$out/confirm-$what.txt"
    awk -v name="$what" -v crc="$crc" -v want=12 -v prompts="$out/heldout-questions.tsv" -f "$p/measure.awk" "$combined" >> "$out/heldout.tsv"
    tail -4 "$out/confirm-$what.txt"
done
printf 'name\tfirst\tlast\ttokens\tcalls\taccepted\tdecode_us\tdecode_tok_s\tms_call\n' > "$out/windows.tsv"
for what in base ffn best; do
    dir="$root/long-$what"
    firmware "$dir" "$what"
    "$out/compare" -strict -target 15 "$root/long-base/long.log" "$dir/long.log" > "$out/long-$what.txt"
    awk -v name="$what" -v crc="$crc" -v want=1 -f "$p/measure.awk" "$dir/long.log" >> "$out/long.tsv"
    awk -v name="$what" -f "$p/windows.awk" "$dir/long.log" >> "$out/windows.tsv"
    tail -2 "$out/long-$what.txt"
done

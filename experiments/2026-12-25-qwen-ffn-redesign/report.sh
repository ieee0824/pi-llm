#!/bin/bash
# Offline. No device, weights, simulation or build environment required.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-25-qwen-ffn-redesign
t=experiments/2026-12-25-qwen-15tps
root=${1:-$p/device}
out=${2:-build/qwen-ffn-redesign/summary}
mkdir -p "$out/traces"
go build -buildvcs=false -o "$out/compare" experiments/2026-12-25-qwen-10tps/compare.go
header='name	crc	answers	positions	post_first	proposed	verified	decode_us	decode_tok_s	host_decode_tok_s	min_tok_s	max_tok_s	ms_per_token	gate_up_ms	down_ms	rest_ms	mean_first_s	total_s	overall_tok_s	peak_c'
echo "$header" > "$out/development.tsv"
echo 'name	input	positions	proposed	verified	first_s	decode_tok_s	gate_up_ms	down_ms' > "$out/per-question.tsv"
echo 'name	width	calls	lo_ms	hi_ms	exec_ms	tmu_ms	idle_ms	ic_miss	uc_miss	l2_miss	all_uc_refs_per_call_both_widths' > "$out/widths.tsv"
export LC_ALL=C
check_board() {
    local dir=$1 end=$1/after.log
    crc=$(sed -n 's/^variant=.* crc=\([a-f0-9]*\)$/\1/p' "$dir/image.txt")
    [[ $crc =~ ^[a-f0-9]{8}$ ]]
    # The first trial finished recording its five answers before a shell
    # error. The following status was taken before switching firmware.
    if [[ $dir == "$root/read2" ]]; then end=$root/edge-ahead/before.log; fi
    for f in "$dir/current.log" "$end"; do
        grep -q "^source=ram image_crc=$crc model_bytes=309012032 model_crc=be34a60c valid=true phase=idle " "$f"
        grep -q '^model=Qwen2.5-Coder-0.5B-Instruct context=4096 kv=BF16 ' "$f"
        grep -q '^mode=Y .*layout=qw41' "$f"
    done
    grep -q '^mode=Y gpu_checked=true ' "$end"
}
ref="$out/traces/read2.log"
for name in read2 $(cd "$root" && for file in */prior.log; do echo "${file%/*}"; done | grep -v '^read2$' | sort); do
    dir="$root/$name"
    check_board "$dir"
    dst="$out/traces/$name.log"
    cat "$dir/pair.log" "$dir/prior.log" > "$dst"
    "$out/compare" -strict "$root/read2/short.log" "$dir/short.log" >/dev/null
    "$out/compare" -strict -target 15 "$ref" "$dst" > "$out/traces/$name.txt"
    awk -v name="$name" -v crc="$crc" -v want=5 -v prompts="$out/per-question.tsv" -f "$p/measure.awk" "$dst" >> "$out/development.tsv"
done
for file in "$t/widths-read2-pair.log" "$root"/widths-*/pair.log; do
    name=read2
    if [[ "$file" != "$t/widths-read2-pair.log" ]]; then
        dir=${file%/*}
        check_board "$dir"
        name=${dir##*/widths-}
    fi
    "$out/compare" -strict "$root/read2/pair.log" "$file" >/dev/null
    awk -v name="$name" -f "$p/widths.awk" "$file" >> "$out/widths.tsv"
done
echo "All development traces match read2, including both scores."
wc -l "$out"/{development,per-question,widths}.tsv

#!/bin/bash
# Check the linked ARM instructions, not just the inline assembly source.
set -euo pipefail
cd "$(dirname "$0")/../.."
b=build/qwen-goal
printf 'variant\tfunction\tVSTM16\tSTM4\tVSTM16_conditional\tloop_stride_words\n'
if (( $# == 0 ));then set -- overfeed fill16 fill32 fillarm;fi
for v in "$@"; do
    [[ $v =~ ^[a-z0-9-]+$ ]]
    kind=$v
    if [[ $(cat "$b/$v/features.txt") == *qwen-fill-arm* ]];then kind=fillarm;fi
    llvm-objdump -d --no-show-raw-insn "$b/$v/kernel.elf" |
    awk -v name="$v" -v v="$kind" '
        BEGIN {split("hal_q_cross hal_q_attention q_rank_run hal_q_map hal_q_gather", funcs)}
        /^[0-9a-f]+ </ {fn=substr($2,2,length($2)-3)}
        /vstmia[[:space:]].*\{s0, .*s15\}/ {vf[fn]++}
        /vstmiane[[:space:]].*\{s0, .*s15\}/ {odd[fn]++}
        /stm[[:space:]].*!.*\{r0, r1, r2, r3\}/ {ar[fn]++}
        /subs[[:space:]].*, #(1|16|32)$/ {d[fn,substr($NF,2)]++}
        END {
            stride=v=="fill32"?32:(v=="overfeed"?1:16)
            for(i=1;i<=5;i++){
                f=funcs[i]
                # Constant trip counts may be unrolled in the baseline.
                if(vf[f]!=(v=="fill32"?2:v=="fill16"?1:0) ||
                   odd[f]!=(v=="fill32"?1:0) || ar[f]!=(v=="fillarm"?4:0) ||
                   (v!="overfeed" && !d[f,stride])) exit 1
                printf "%s\t%s\t%d\t%d\t%d\t%s\n", name,f,vf[f],ar[f],odd[f],(v=="overfeed"?"-":stride)
            }
        }'
done

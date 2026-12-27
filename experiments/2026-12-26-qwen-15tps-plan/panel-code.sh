#!/bin/bash
# Count call sites and transfers in the device image, not in the source.
set -euo pipefail
cd "$(dirname "$0")/../.."
b=build/qwen-goal
printf 'variant\tcall_mul\tcall_span\tcall_interleave\tvmov_from_d\tspan_stride\n'
for v in panel256 panelreg;do
    llvm-objdump -d --no-show-raw-insn "$b/$v/kernel.elf" |
        awk -v v="$v" '
        /^[0-9a-f]+ </{f=$2}
        f=="<hal_q_cascade_panel>:" && /[[:space:]]bl[[:space:]]/{
            if(/<qw_mul_checked>/) a++
            if(/<qw_feed_span>/) b++
            if(/<qw_interleave2>/) c++
        }
        f=="<qw_feed_span>:" && /vmov[[:space:]]+r[0-9]+, r[0-9]+, d[0-9]+/ {mv++}
        f=="<qw_feed_span>:" && /lsl[[:space:]]+lr, r3, #2$/ {stride++}
        END {
            reg=v=="panelreg"
            if(a!=2*!reg || b!=reg || c!=2-reg || mv!=8*reg || stride!=reg)exit 1
            printf "%s\t%d\t%d\t%d\t%d\t%d\n",v,a,b,c,mv,stride
        }'
done

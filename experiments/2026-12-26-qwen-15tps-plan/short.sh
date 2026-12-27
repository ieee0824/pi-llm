#!/bin/bash
# Stage the already replayed FFN programs without changing the normal builds.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
name=${1:?variant}
case $name in
    shortback|leadback|four|paired|unrolled|shortmix) ;;
    *) exit 2 ;;
esac
src=ja/sarashina
root="build/qwen-goal/$name/test-tree"
dst=$root/$src
mkdir -p "$root"/{ja/hundred,qpu}
cp -R "$src" "$root/ja/"
cp uart.h usb.h prompt.h "$root/"
cp qpu/*.h "$root/qpu/"
cp ja/hundred/sd_pio.h "$root/ja/hundred/"
case $name in
    shortback|unrolled|shortmix)
        cp experiments/2026-12-26-ffn-issue/gemv4qwenshortback.inc "$dst/gemv4qwenspan2.inc" ;;
esac
case $name in
    leadback|unrolled)
        cp experiments/2026-12-26-ffn-single/gemv4qwenleadbranch.inc "$dst/gemv4qwenspan1.inc" ;;
esac
case $name in
    four|paired|unrolled|shortmix)
        pair=1
        if [[ $name == four ]];then pair=0;fi
        # Rust format string, so double the register list braces only.
        awk -v pair="$pair" -v code="$p/quad.S" '
            /^    \.global qw_mul_checked$/ {
                on=1;begin++
                print ".if !{early}\n.error \"H12 needs early multiply\"\n.endif"
                print ".set PAIR_WRITES," pair
                while ((getline line <code)>0) {
                    gsub(/{/,"{{",line);gsub(/}/,"}}",line)
                    print line
                }
                close(code)
            }
            !on {print}
            /^    \.size qw_mul_checked,/ {on=0;last++}
            END {if(on || begin!=1 || last!=1)exit 1}
        ' "$src/src/qwen/accel.rs" >"$dst/src/qwen/accel.rs" ;;
esac
echo "$dst"

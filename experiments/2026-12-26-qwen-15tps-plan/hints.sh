#!/bin/bash
# Only adjust memory hints in a disposable copy. Do not expose unsuccessful
# distances as public presets. A PLD sent to an end address is skipped.
set -euo pipefail
cd "$(dirname "$0")/../.."
name=${1:?variant}
case $name in
    fill16|fill32|fillarm) ;;
    batch64|batch128|batch384|batch512|batch768|batch1152) ;;
    touch32|touch64|early32|early64|early96|early128) ;;
    fetch0|fetch32|fetch64|fetch96|fetch128|fetch160|fetch192|fetch224|fetch256|fetch320|fetchc|fetchm|lines64|lines128|lines192) ;;
    *) exit 2 ;;
esac
root="build/qwen-goal/$name/test-tree"
src=ja/sarashina
dst=$root/$src
mkdir -p "$root"/{ja/hundred,qpu}
cp -R "$src" "$root/ja/"
cp uart.h usb.h prompt.h "$root/"
cp qpu/*.h "$root/qpu/"
cp ja/hundred/sd_pio.h "$root/ja/hundred/"
if [[ $name == fill* ]];then
    n=${name:4}
    if [[ $n == arm ]];then n=4;fi
    cp "$(dirname "$0")/fill.h" "$dst/trial_fill.h"
    awk -v n="$n" '
        /^static inline void q_poison\(float \*dst,u32 count\) \{/ {
            print "#define TRIAL_FILL " n
            print "#include \"trial_fill.h\""
            skip=1;poison++;next
        }
        skip {if ($0=="}") skip=0; next}
        /^static inline void q_fill_result\(float \*dst,u32 count\) \{/ {
            print "#define q_fill_result q_trial_other"
            skip=1;other++;next
        }
        /q_fill_result\(q_result,/{hits++}
        {print}
        END {if(poison!=1 || other!=1 || hits!=5 || skip) exit 1}
    ' "$src/qpu.h" >"$dst/qpu.h"
elif [[ $name == batch* ]];then
    n=${name:5}
    sed "s/enum { feed_step=256 }/enum { feed_step=$n }/" "$src/qfeed.h" > "$dst/qfeed.h"
    grep -q "enum { feed_step=$n }" "$dst/qfeed.h"
elif [[ $name == touch* || $name == early* ]];then
    n=${name:5}
    awk -v n="$n" '
        {print}
        /^    vneg.f32 s8,s8$/ {
            changes++
            print "    cmp r2,#" n/4
            print "    bls 9f"
            print "    pld [r0,#" n "]"
            print "9:"
        }
        END {if(changes!=1) exit 1}
    ' "$src/src/qwen/gate_run.S" > "$dst/src/qwen/gate_run.S"
elif [[ $name == lines* ]];then
    n=${name#lines}
    awk -v n="$n" '
        /#elif defined\(QWEN_PREFETCH_PAIR\)/ {on=1; print;next}
        on && /#endif/ {
            changes++
            print "    \"cmp r3,#" (n/4+8) "\\n\""
            print "    \"bls 2f\\n\""
            for(j=0;j<=32;j+=32)
                for(k=1;k<=2;k++)
                    print "    \"pld [r" k ",#" (n+j) "]\\n\""
            print "    \"2:\\n\""
            on=0
        }
        !on {print}
        END {if(changes!=1 || on) exit 1}
    ' "$src/qinput.h" > "$dst/qinput.h"
else
    a=${name#fetch}
    b=$a
    if [[ $name == fetchc ]];then a=128;b=96;fi
    if [[ $name == fetchm ]];then a=96;b=128;fi
    awk -v a="$a" -v b="$b" '
        /^    pld \[r0,#96\]$/ {
            changes++
            n=changes==1?a:b
            if(n>0) {
                print "    cmp r2,#" n/4
                print "    bls 8f"
                print "    pld [r0,#" n "]"
                if(changes==2) print "    pld [r1,#" n "]"
                print "8:"
            }
            next
        }
        /^    pld \[r1,#96\]$/ {second++; next}
        {print}
        END {if(changes!=2 || second!=1) exit 1}
    ' "$src/src/qwen/accel.rs" > "$dst/src/qwen/accel.rs"
fi
echo "$dst"

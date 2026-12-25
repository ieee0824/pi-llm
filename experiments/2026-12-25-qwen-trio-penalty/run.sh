#!/bin/bash
# Explicit USB measurement only. Never transfer images or reset the board here.
set -euo pipefail
cd "$(dirname "$0")/../.."
export LC_ALL=C
p=experiments/2026-12-25-qwen-trio-penalty
stage=${1:?old, dev, check1, or check2}
crc=${2:?expected RAM image CRC}
root=${3:?new directory for traces}
client=${PILLM:-./build/pillm}
case "$stage" in
    old) test "$crc" = 5e665404; file=dev; passes=1 ;;
    dev) file=dev; passes=3 ;;
    check1|check2) file=heldout; passes=4 ;;
    *) exit 2 ;;
esac
[[ $crc =~ ^[0-9a-f]{8}$ ]]
mkdir "$root"
status() {
    "$client" dev status > "$root/$1.txt"
    grep -q "^source=ram image_crc=$crc model_bytes=309012032 model_crc=be34a60c valid=true phase=idle " "$root/$1.txt"
    grep -q '^mode=Y gpu_checked=true .*layout=qw41$' "$root/$1.txt"
    grep -q 'context=4096 kv=BF16' "$root/$1.txt"
}
status before
measure() {
        local q=$1 name=$2 text=$3 log flags
        flags=()
        case "$name" in
            B) flags=(--repeat-penalty=1.05) ;;
            C) flags=(--repeat-penalty=1.10) ;;
            D) flags=(--repeat-penalty=1.20 --repeat-ngram=4) ;;
        esac
        log="$root/$q-$name.log"
        echo "$q-$name" >> "$root/order.txt"
        "$client" dev ask --qwen --trace --length 256 ${flags[@]+"${flags[@]}"} -- "$text" </dev/null >"$log" 2>&1
        awk '/^STATS / {
            for(i=2;i<=NF;i++){split($i,x,"=");s[x[1]]=x[2]+0}
            if(!("flags" in s)||s["flags"]||!("boost_error" in s)||s["boost_error"]||s["temp_mc"]<=0||s["temp_mc"]>=79000||s["v3d"]<299995000||s["v3d"]>300005000||s["run_arm"]<999995000||s["run_arm"]>1000005000||s["end_arm"]<999995000||s["end_arm"]>1000005000||s["idle_arm"]<699995000||s["idle_arm"]>700005000)exit 2
            n++
        } /^RESULT / {r++}
        END {if(n!=1||r!=1||!s["decode_us"])exit 3
             printf "%s tokens=%d decode=%.4f hit=%d/%d temp=%.1f\n", FILENAME,s["tokens"],(s["tokens"]-1)*1e6/s["decode_us"],s["verified"],s["proposed"],s["temp_mc"]/1000
        }' "$log"
        if [[ $stage != old ]]; then
            case "$name" in
                A) setting='100 repeat_n=1' ;;
                B) setting='105 repeat_n=1' ;;
                C) setting='110 repeat_n=1' ;;
                D) setting='120 repeat_n=4' ;;
            esac
            grep -aq "^STATS .* repeat_x100=$setting " "$log"
        fi
        # A passive cooldown at the end of a long response reduces thermal drift.
        if [[ $stage == check* ]] && grep -aEq ' temp_mc=7[7-9][0-9]{3} ' "$log"; then
            sleep 30
        elif [[ $stage == check* ]] && grep -aEq ' temp_mc=7[5-6][0-9]{3} ' "$log"; then
            sleep 18
        elif grep -aEq ' temp_mc=7[5-9][0-9]{3} ' "$log"; then
            sleep 12
        fi
}
names=(A B C D)
if [[ $stage == dev ]]; then
    # First establish that OFF still reproduces the previously deployed
    # firmware. The score words must match too, not just the printed text.
    q=0
    while IFS= read -r text; do
        q=$((q+1))
        measure "$q" A "$text"
        rows='/^INPUT /{print} /^TOKEN /{print $1,$2,$3,$4,$5,$6}'
        cmp <(awk "$rows" "$p/device/old/$q-A.log") <(awk "$rows" "$root/$q-A.log")
    done < "$p/dev.txt"
    names=(B C D)
fi
q=0
while IFS= read -r text; do
    q=$((q+1))
    for ((i=0; i<passes; i++)); do
        k=$(((q-1+i)%passes))
        if [[ $stage == check2 ]]; then k=$(((q+2-i)%4)); fi
        measure "$q" "${names[$k]}" "$text"
    done
done < "$p/$file.txt"
status after

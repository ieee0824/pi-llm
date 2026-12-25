#!/bin/bash
# Extra correctness checks after both timed rounds. Does not update the Pi.
set -euo pipefail
cd "$(dirname "$0")/../.."
export LC_ALL=C
out=${1:?supply a new directory}
mkdir "$out"
client=${PILLM:-./build/pillm}
"$client" dev status > "$out/before.txt"
grep -q '^source=ram image_crc=616d01b8 model_bytes=309012032 model_crc=be34a60c valid=true phase=idle ' "$out/before.txt"
grep -q '^mode=Y gpu_checked=true .*layout=qw41$' "$out/before.txt"
grep -q '^greedy_penalty=true$' "$out/before.txt"
verify_probe() {
    local log=$1
    awk '/^STATS / {
        for(i=2;i<=NF;i++) { split($i,x,"="); s[x[1]]=x[2]+0 }
        if(!("flags" in s)||s["flags"]||!("boost_error" in s)||s["boost_error"]||s["temp_mc"]<=0||s["temp_mc"]>=79000||s["run_arm"]<999995000||s["end_arm"]<999995000||s["idle_arm"]>700005000||s["v3d"]<299995000)exit 2
        n++
    } END { if(n!=1)exit 3 }' "$log"
    grep -a '^RESULT ' "$log"
    if grep -aEq ' temp_mc=7[7-9][0-9]{3} ' "$log"; then
        sleep 30
    elif grep -aEq ' temp_mc=7[5-6][0-9]{3} ' "$log"; then
        sleep 18
    fi
}
for k in 1.00 1.20; do
    log="$out/ones-$k.log"
    "$client" dev ask --qwen --trace --repeat-penalty="$k" --repeat-ngram=4 --length 7 '1111111111' </dev/null >"$log"
    verify_probe "$log"
done
# Does the ninth position trigger a full rescan? These are diagnostic
# prefixes only. No shortened answer belongs in the throughput benchmark.
for c in A B C D; do
    flags=()
    case "$c" in
        B) flags=(--repeat-penalty=1.05) ;;
        C) flags=(--repeat-penalty=1.10) ;;
        D) flags=(--repeat-penalty=1.20 --repeat-ngram=4) ;;
    esac
    for n in 8 9; do
        log="$out/x86-$c-$n.log"
        "$client" dev ask --qwen --trace --length "$n" ${flags[@]+"${flags[@]}"} 'x86 asmは？' </dev/null >"$log"
        verify_probe "$log"
    done
done
printf '%s\n' 'Goでhello worldやって' /quit |
    "$client" dev chat --qwen --keep-open --length 256 --repeat-penalty=1.20 --repeat-ngram=4 |
    sed 's/[[:blank:]]*$//' >"$out/chat.txt"
"$client" dev status > "$out/after.txt"
cmp "$out/before.txt" "$out/after.txt"

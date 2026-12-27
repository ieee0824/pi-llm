#!/bin/bash
# Follow the selection back to the early trials. The offline analysis checks
# the contents of each block. This also checks the order across named studies.
set -euo pipefail
export LC_ALL=C
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
data=${1:?directory containing extracted blocks}
pick() {
    awk -F '\t' '$9=="true"{n++;print $1} END{if(n!=1)exit 1}' "$p/tables/$1-pick.tsv"
}
validate() {
    local stage=$1 list line v kind opt pass block rest
    list=$(awk -v k="$stage" '$1==k{n++;for(i=3;i<=NF;i++)print $i}END{if(n!=1)exit 1}' "$p/studies.txt")
    line=$(bash "$p/plans.sh" "$@")
    if [[ $(cut -f5 <<< "$line") != "$list" ]];then
        echo "block order mismatch: $stage" >&2
        exit 1
    fi
    while read -r v kind opt pass block rest; do
        [[ -z $rest && $block =~ ^[a-z0-9-]+$ ]]
        grep -Eq "^variant=$v crc=[0-9a-f]{8} stage=$kind pass=$pass order=$opt$" "$data/$block/image.txt"
    done <<< "$line"
    echo "order OK: $stage"
}
validate transfer
case $(pick transfer) in
    passo2) joined=joinpass ;;
    passadd2) joined=joinadd ;;
    turnadd2) joined=jointurn ;;
    *) exit 1 ;;
esac
validate combined "$joined"
g=$(pick combined)
[[ $g == "$joined" || $g == staged3 || $g == overfeed ]]
validate combo "$g" "${g}r"
winner=$(awk 'NR==3{print $1}' "$p/tables/frozen.tsv")
# Check why G alone was frozen in this study. On both passes adding R
# improved D slightly but cost time on A. Use raw microseconds, never
# rounded rates or the held-out questions, to verify this comparison.
awk -F '\t' -v g="$g" '
    NR==1 {if($6!="decode_us")exit 1; next}
    $3==0 {next}
    {
        if($4!=8 || $6<=0 || time[$1,$2,$3])exit 1
        time[$1,$2,$3]=$6
        n++
    }
    END {
        if(n!=16)exit 1
        for(i=1;i<=2;i++) {
            for(j=1;j<=2;j++) {
                o=(j==1?"A":"D")
                if(!(time[g,o,i]>0 && time[g,o,i]<time["old",o,i] &&
                    time["old",o,i]<time["price",o,i]))exit 1
            }
            if(!(time[g "r","A",i]>time[g,"A",i] &&
                time[g "r","D",i]>0 && time[g "r","D",i]<time[g,"D",i]))exit 1
        }
    }
' "$p/tables/combo.tsv"
[[ $winner == "$g" ]]
echo "frozen choice OK: $winner"
for stage in final long metering; do
    validate "$stage" "$winner"
done

# The timing-only run may be used for cost estimates if the timer changes
# total decode duration by at most 1% in each setting across both passes.
awk -F '\t' -v g="$winner" '
    NR==1 {if($6!="decode_us")exit 1; next}
    $3==0 {
        if($4!=8 || $6<=0 || time[$1,$2])exit 1
        time[$1,$2]=$6
        n++
    }
    END {
        if(n!=4)exit 1
        for(i=1;i<=2;i++) {
            o=(i==1?"A":"D")
            ref=time[g,o]; measured=time["meter",o]
            if(ref<=0 || 100*measured<99*ref || 100*measured>101*ref)exit 1
        }
    }
' "$p/tables/metering.tsv"
echo "timing overhead OK"

# The long comparison repeats the two existing questions at a higher
# token limit. Compare all 256 common IDs and score words, not timings.
prefix() {
    awk '/^TOKEN / && $2 <= 256 {print $2,$3,$4,$5,$6}' "$1"
}
for q in 4 8; do
    a="$data/combo1-old/$q-D.log"
    b="$data/long1-old/$q-D.log"
    [[ $(prefix "$a" | wc -l) -eq 256 ]]
    cmp <(prefix "$a") <(prefix "$b")
done
echo "long prefixes OK"

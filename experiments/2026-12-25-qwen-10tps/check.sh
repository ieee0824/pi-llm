#!/bin/bash
# Offline only. Keep selection equivalence separate from exact top-two
# equivalence. Use real traces, never estimator or emulator times.
set -euo pipefail
cd "$(dirname "$0")/../.."
d=experiments/2026-12-25-qwen-10tps
z=experiments/2026-12-25-qwen-5tps
tag=${1:-trio}
case "$tag" in trio|trio-recall) ;; *) exit 2 ;; esac
(cd "$d/assets" && shasum -a256 -c SHA256SUMS)
# compare.go is also used for exploratory runs, where a divergence is a
# legitimate result. The archived comparisons below must retain all IDs.
compare() {
    go run "$d/compare.go" "$@" | awk '
        { print }
        $1 ~ /^complete_equal=/ {
            split($1, c, /[=\/]/)
            if (c[2] != c[3]) bad=1
            seen++
        }
        END { if (bad || !seen) exit 1 }
    '
}
# The strict assertion is only between variants that preserve operation order.
compare -confirm "$d"/{base,strict,full,speed}-confirm.log
compare -confirm -strict "$d"/{base,strict}-confirm.log
compare -confirm "$d"/{base,speed,search}-confirm2.log
compare -confirm "$d"/{base,search,trio,recall,trio-recall}-confirm3.log |
    awk '{print} $1=="confirm_ok=true" {passed++}
         $1=="confirm_ok=false" {missed++}
         END {if (passed!=4 || missed!=1) exit 1}'
compare -confirm -strict "$d"/{search,trio}-confirm3.log
compare -confirm -strict "$d"/{recall,trio-recall}-confirm3.log
for part in pair prior long 512; do
    compare -strict "$d/turncheck-$part.log" "$d/triocheck-$part.log"
done
go run "$d/cost.go" "$d"/{speed,search}-confirm2.log "$d"/{search,trio,recall,trio-recall}-confirm3.log
# Build the independent reference for twelve different inputs in memory.
first_rounds() {
    for f in "$d"/base-{confirm,confirm2,confirm3}.log; do
        awk '{print} /^RESULT/ && ++n==4 {exit} END{if(n!=4) exit 1}' "$f"
    done
}
first_rounds | compare /dev/stdin "$d/$tag-cross.log"
compare "$z/final-512.log" "$d/$tag-512.log"
if [[ $tag = trio ]]; then
    compare -strict "$d/triocheck-512.log" "$d/$tag-512.log"
fi
compare "$z/final-sample42.log" "$d/$tag-sample42.log"
for mode in repeat sample42; do
    log=$d/$tag-$mode.log
    compare "$log"
    # Reusing the prefix can change rounding. The output IDs should agree.
    awk -v mode="$mode" '
        /^PREFIX / { if ($2!=(run==2 ? 40 : 0)) exit 1; reused++ }
        /^INPUT / { run++; if(NF!=42 || run>2) exit 1 }
        /^TOKEN / {
            if ($2!=++count[run]) exit 1
            if(run==1) a[$2]=$3; else if($3!=a[$2]) exit 1
        }
        /^STATS / {
            if(mode=="sample42" && ($0 !~ / proposed=0 / || $0 !~ / offered=0 / || $0 !~ / search_n=0 /)) exit 1
        }
        END{if(run!=2 || reused!=2 || count[1]!=24 || count[2]!=24)exit 1}
    ' "$log"
done
echo "Verified archives for $tag"

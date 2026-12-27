#!/bin/bash
# Rebuild the proposal estimates, excluding the twelve new questions.
# --cached still validates all prompts, output IDs and score runner IDs.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
b=build/qwen-goal
[[ ${1:-} == "" || ${1:-} == --cached ]] || exit 2
echo 'a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf  build/qwen/boot/model.sfm' | shasum -a 256 -c -
(cd experiments/2026-12-25-qwen-10tps/assets && shasum -a 256 -c SHA256SUMS)
bash "$p/router.sh" test
tmp=$(mktemp -d "$b/estimate.XXXXXX")
if [[ ${1:-} != --cached || ! -f "$b/retrieval.bin" ]]; then
    bash "$p/router.sh" lookup build > "$tmp/retrieval-index.tsv"
    cmp "$tmp/retrieval-index.tsv" "$p/tables/retrieval-index.tsv"
fi
awk -F'\t' 'NR==2{print $9"  build/qwen-goal/retrieval.bin"}' "$p/tables/retrieval-index.tsv" | shasum -a 256 -c -
verify() {
    local name=$1 op=$2 phase=$3
    bash "$p/router.sh" "$op" "$phase" "$p/tables/${4:-prices}.tsv" > "$tmp/$name.tsv"
    cmp "$p/tables/$name.tsv" "$tmp/$name.tsv"
    echo "$name OK"
}
for part in dev check1;do
    if [[ ${1:-} != --cached ]];then
        bash "$p/router.sh" project "$part"
    fi
    verify "metering-routes-$part" cost "$part" metering-prices
    if [[ $part == dev ]];then
        verify routes cost dev
        verify budget-routes cost dev budget-prices
        verify value value dev
        verify calibration calibration dev
    else
        verify check-routes cost check1
        verify budget-check-routes cost check1 budget-prices
    fi
    for key in suffix third adapt;do
        verify "$key-$part" "$key" "$part"
    done
    for key in lens discount blend lookup;do
        if [[ $part == dev ]];then
            verify "$key-dev" "$key" dev
        else
            bash "$p/router.sh" "$key" check1 "$p/tables/prices.tsv" "$tmp/$key-dev.tsv" > "$tmp/$key-check1.tsv"
            cmp "$p/tables/$key-check1.tsv" "$tmp/$key-check1.tsv"
            echo "$key-check1 OK"
        fi
    done
done

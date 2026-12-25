#!/bin/bash
# Explicit hardware experiment. Only reuses the QW41 C model already in
# RAM. No SD writes. Never force an update after a fault or disconnect.
set -euo pipefail
# A length cap can split a UTF-8 code point in TEXT. Parse the numeric
# protocol fields as bytes, leaving the original payload unchanged.
export LC_ALL=C
cd "$(dirname "$0")/../.."
p=experiments/2026-12-25-qwen-ffn-redesign
t=experiments/2026-12-25-qwen-15tps
z=experiments/2026-12-25-qwen-5tps
root=build/qwen-ffn-redesign
name=${1:?specify the built variant}
dest=${2:?specify a new directory for the logs}
mode=${3:-dev}
[[ $name =~ ^[a-z0-9-]+$ ]]
case $mode in
    dev|short|pair|long|load|round1|round2|round3) ;;
    *) echo "unknown test $mode" >&2; exit 2;;
esac
img=$root/$name/boot/kernel.img
match=()
case $name in
    prior-read2) img=build/qwen-15tps/read2/boot/kernel.img; match=(flow1 issue2) ;;
    gate-run|gate-bank|widths-gate-run|widths-gate-bank)
        img=build/qwen-15tps/$name/boot/kernel.img
        match=(flow1 issue2) ;;
    prior-trio) img=build/qwen-trio/boot/kernel.img ;;
    edge-read2|edge-gate-run|edge-gate-bank) match=(flow1 issue2 edge2) ;;
    edge-vfp-fuse[123]|edge-vfp-sync-fuse[123]|widths-edge-vfp-fuse[123])
        match=(fuse1 fuse2 edge2) ;;
    edge-vfp-fold[123]|edge-vfp-sync-fold[123]|widths-edge-vfp-fold[123]|suf[123]-edge-vfp-fold2)
        match=(fold1 fold2 edge2) ;;
    edge-vfp-penta[123]|widths-edge-vfp-penta[123])
        match=(penta1 penta2 edge2) ;;
    edge-vfp-spillwide2|widths-edge-vfp-spillwide2)
        match=(fold1 fold2 octave2 edge2 spillwide2) ;;
    edge-vfp-spill2|widths-edge-vfp-spill2)
        match=(fold1 fold2 octave2 edge2 spill2) ;;
    edge-vfp-span2|widths-edge-vfp-span2|suf3-edge-vfp-span2|widths-suf3-edge-vfp-span2|price-suf3-edge-vfp-span2)
        match=(fold1 fold2 span1 span2 spanpair spanquad edge2) ;;
    qwen-trio-ffn-span)
        img=build/qwen-trio-ffn-span/boot/kernel.img
        match=(fold1 fold2 span1 span2 spanpair spanquad edge2) ;;
    qwen-trio-ffn)
        img=build/qwen-trio-ffn/boot/kernel.img
        match=(fold1 fold2 octave2 edge2) ;;
    edge-vfp-octave2|widths-edge-vfp-octave2|suf3-edge-vfp-octave2|widths-suf3-edge-vfp-octave2)
        match=(fold1 fold2 octave2 edge2) ;;
    edge-vfp-warm2|widths-edge-vfp-warm2)
        match=(fold1 warm2 edge2) ;;
    edge-vfp-braid[123]|widths-edge-vfp-braid[123])
        match=(braid1 braid2 edge2) ;;
    read2) match=(flow1 issue2) ;;
    widths-stage192|stage192) match=(cont1 cont2 contpair contquad) ;;
    edge-oct|widths-edge-oct|edge-up-oct|edge-vfp-up-oct|widths-edge-vfp-up-oct) match=(oct1 oct2 roll1 roll2 edge2 contpair contquad) ;;
    edge-linear|widths-edge-linear) match=(linear1 linear2 edge2 linearpair linearquad) ;;
    edge-roll|widths-edge-roll) match=(roll1 roll2 edge2 contpair contquad) ;;
    edge-tile|widths-edge-tile) match=(tile1 tile2 edge2 contpair contquad) ;;
    edge-ahead|widths-edge-ahead) match=(ahead1 byte2 edge2 contpair contquad) ;;
    *) echo "unrecognized image $name" >&2; exit 2;;
esac
test -s "$img"
mkdir "$dest"
crc=$("$root/image" "$img" ${match[@]+"${match[@]}"} 2> "$dest/image.txt")
echo "variant=$name crc=$crc" | tee -a "$dest/image.txt"
if [[ $name == prior-read2 ]]; then test "$crc" = 702fbcd6; fi
if [[ $name == prior-trio ]]; then test "$crc" = b6aa8a4d; fi
board_status() {
    ./build/pillm dev status | tee "$dest/$1.log"
    grep -q "^source=ram image_crc=$2 model_bytes=309012032 model_crc=be34a60c valid=true phase=idle " "$dest/$1.log"
    grep -q '^mode=Y .*layout=qw41' "$dest/$1.log"
    if [[ $1 == after && $mode != load ]]; then
        grep -q '^mode=Y gpu_checked=true ' "$dest/$1.log"
    fi
}
board_status before '[0-9a-f]*'
if [[ $name == *spillwide2 ]]; then
    # Only attempt this kernel after a live, checked four-group version.
    # Firmware checks the hardware reservation again before any spill.
    grep -q '^mode=Y gpu_checked=true ' "$dest/before.log"
    ./build/pillm dev chat --qwen --keep-open --trace --length 2 < "$p/vpm.txt" > "$dest/vpm.log" 2>&1
    awk '/^STATS / { for(i=1;i<=NF;i++)if($i ~ /^vpm_user_256b=[0-9]+$/){split($i,x,"="); if(x[2]>=4 && x[2]<=31)ok++} } END{exit (ok!=1)}' "$dest/vpm.log"
fi
./build/pillm dev run --if-changed "$img" 2>&1 | tee "$dest/boot.log"
board_status current "$crc"
validate() {
    awk -v want="$2" '/^STATS /{
         delete x
         for(i=2;i<=NF;i++){split($i,a,"=");x[a[1]]=a[2]+0}
         if(!("flags" in x)||x["flags"]||!("boost_error" in x)||x["boost_error"]||x["temp_mc"]<=0||x["temp_mc"]>=79000||x["tokens"]<2||x["v3d"]<299995000||x["v3d"]>300005000||x["run_arm"]<999995000||x["run_arm"]>1000005000||x["end_arm"]<999995000||x["end_arm"]>1000005000||x["idle_arm"]<699995000||x["idle_arm"]>700005000) exit 2
         n++
         total+=x["tokens"]-1; us+=x["decode_us"]
    } /^RESULT / { r++ }
    END {if(n!=want || r!=want || !us)exit 3; printf "%s count=%d tokens=%d decode=%.5f tok/s\n",FILENAME,n,total,total*1e6/us}' "$dest/$1.log"
}
case $mode in
    dev|pair|short)
        # Sample one short C answer for an independent startup check.
        bash "$z/bench.sh" short > "$dest/short.log" 2>&1
        validate short 1
        if [[ $mode != short ]]; then
            bash "$z/bench.sh" pair > "$dest/pair.log" 2>&1
            validate pair 2
        fi
        if [[ $mode == dev ]]; then
            ./build/pillm dev chat --qwen --keep-open --trace --length 48 < "$z/holdout.txt" > "$dest/prior.log" 2>&1
            validate prior 3
        fi ;;
    long)
        ./build/pillm dev chat --qwen --keep-open --trace --length 256 < "$z/long.txt" > "$dest/long.log" 2>&1
        validate long 1 ;;
    round[123])
        bash "$z/bench.sh" short > "$dest/short.log" 2>&1
        validate short 1
        awk -v i="${mode#round}" '{s[NR-1]=$0} END {if(NR!=4)exit 1; for(j=0;j<4;j++)print s[(i+j-1)%4]}' "$t/holdout.txt" |
            ./build/pillm dev chat --qwen --keep-open --trace --length 48 > "$dest/confirm.log" 2>&1
        validate confirm 4 ;;
    load) ;;
esac
board_status after "$crc"
# Optional prebuilt offline verifier. When running a sequence, stop at the
# first changed decision before installing the next RAM kernel.
if [[ $mode == dev && -n ${FFN_VERIFY:-} ]]; then
    test -x "$FFN_VERIFY"
    cat "$dest/pair.log" "$dest/prior.log" > "$dest/combined.log"
    "$FFN_VERIFY" -target 15 -strict "$root/read2-5.log" "$dest/combined.log" > "$dest/compare.log"
fi

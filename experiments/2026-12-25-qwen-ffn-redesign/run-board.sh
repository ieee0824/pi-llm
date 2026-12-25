#!/bin/bash
# Uses a real Pi with QW41 already in RAM. No SD writes. This is not
# part of an offline verification or of make. Never retry a fault here.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-25-qwen-ffn-redesign
out=build/qwen-ffn-redesign
phase=${1:?supply round1, round2, round3 or long}
root=${2:?supply an output directory}
case "$phase" in
    round1|round3) order=(base best trio ffn); trace=confirm ;;
    round2) order=(best base ffn trio); trace=confirm ;;
    long) order=(base ffn best); trace=long ;;
    *) exit 2 ;;
esac
mkdir -p "$root"
check="$out/verify-rotation"
test -x "$check"
# Preflight all images before sending anything to the board.
for id in "${order[@]}"; do
    case "$id" in
        base) name=prior-read2; img=build/qwen-15tps/read2; crc=702fbcd6 ;;
        trio) name=prior-trio; img=build/qwen-trio; crc=b6aa8a4d ;;
        ffn) name=qwen-trio-ffn; img=build/$name; crc=cc44712a ;;
        best) name=qwen-trio-ffn-span; img=build/$name; crc=5e665404 ;;
    esac
    test ! -e "$root/$phase-$id"
    test "$("$out/image" "$img/boot/kernel.img")" = "$crc"
done
for id in "${order[@]}"; do
    case "$id" in
        base) name=prior-read2 ;;
        trio) name=prior-trio ;;
        ffn) name=qwen-trio-ffn ;;
        best) name=qwen-trio-ffn-span ;;
    esac
    bash "$p/board.sh" "$name" "$root/$phase-$id" "$phase"
    # The two complete images in the primary pair must give bit-identical
    # generation and finish without flags, faults or a different EOS.
    ref="$root/$phase-base/$trace.log"
    if [[ -f $ref && $id != trio ]]; then
        for other in best ffn; do
            f="$root/$phase-$other/$trace.log"
            if [[ -f $f ]]; then "$check" -strict -target 15 "$ref" "$f" | tail -2; fi
        done
    fi
done

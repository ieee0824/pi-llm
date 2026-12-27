#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
b=build/qwen-goal
case ${1:-hints} in
    hints) set -- lines64 lines128 lines192 fetch0 fetch32 fetch64 fetch128 ;;
    range) set -- fetch96 fetch160 fetch192 fetch224 fetch256 fetch320 fetchc fetchm ;;
    *) exit 2 ;;
esac
for v; do
    # Extract opcodes and strip branch destinations. Only the candidate
    # region contains hints. All ordinary accesses and tests are unchanged.
    names=qw_interleave2,qw_copy_checked,qw_mul_checked
    llvm-objdump -d --disassemble-symbols=$names "$b/$v/kernel.elf" > "$b/$v/hints.txt"
    test "$(grep -Ec '<qw_[[:alnum:]_]+>:' "$b/$v/hints.txt")" -eq 3
    if [[ $v == lines* ]];then
        d=${v#lines}
        expect=$(printf "f5d1f%03x f5d2f%03x f5d1f%03x f5d2f%03x f5d0f060 f5d0f060 f5d1f060" "$d" "$d" $((d+32)) $((d+32)))
    else
        d=${v#fetch};expect=""
        if [[ $d != 0 ]];then
            e=$d
            if [[ $d == c ]];then d=128;e=96;fi
            if [[ $d == m ]];then d=96;e=128;fi
            expect=$(printf "f5d0f%03x f5d0f%03x f5d1f%03x" "$d" "$e" "$e")
        fi
    fi
    actual=$(awk '$3=="pld" {print $2}' "$b/$v/hints.txt"|paste -sd ' ' -)
    test "$actual" = "$expect"
    printf '%s PLD [%s]\n' "$v" "$actual"
    bash "$p/dispatch.sh" "$v"
done

#!/bin/bash
# Compare the exact ARM routines selected by the link against separately tested
# images. Function sizes and addresses come from the corresponding ELFs. Use
# layout.sh separately to verify the provenance of the complete binaries.
set -euo pipefail
export LC_ALL=C
cd "$(dirname "$0")/../.."
b=build/qwen-goal
v=${1:?provide candidate followed by reference:qw_name[,qw_name...]}
shift
[[ $v =~ ^[a-z0-9-]+$ && $# -ge 1 ]]
tmp=$(mktemp -d "$b/arm-match.XXXXXX")
extract() {
    local candidate=$1 symbol=$2 output=$3 addr bytes
    if ! test -s "$tmp/$candidate.txt"; then
        llvm-nm --print-size "$b/$candidate/kernel.elf" > "$tmp/$candidate.txt"
    fi
    read -r addr bytes < <(awk -v label="$symbol" '$4==label && $3~/^[Tt]$/{print "0x"$1,"0x"$2}' "$tmp/$candidate.txt")
    (( addr >= 32768 && bytes > 0 && bytes % 4 == 0 ))
    dd if="$b/$candidate/boot/kernel.img" bs=1 skip=$((addr-32768)) count=$((bytes)) 2>/dev/null > "$output"
    (( $(wc -c < "$output") == bytes ))
}
for spec in "$@"; do
    [[ $spec =~ ^[a-z0-9-]+:qw_[a-z0-9_]+(,qw_[a-z0-9_]+)*$ ]]
    ref=${spec%%:*}
    test "$v" != "$ref"
    names=${spec#*:}
    for f in ${names//,/ };do
        extract "$v" "$f" "$tmp/candidate"
        extract "$ref" "$f" "$tmp/reference"
        cmp "$tmp/candidate" "$tmp/reference"
        printf '%s\t%s\t%s\t%d\t%s\n' "$v" "$ref" "$f" "$(wc -c < "$tmp/candidate")" "$(shasum -a 256 "$tmp/candidate" |cut -d' ' -f1)"
    done
done

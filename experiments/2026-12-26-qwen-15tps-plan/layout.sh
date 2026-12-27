#!/bin/bash
# With no arguments, measure the ELFs actually used by registered trials.
# With two arguments, cross-check just the archived identities offline.
set -euo pipefail
export LC_ALL=C
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
b=build/qwen-goal
case $# in
    0) dir=$b/device ;;
    2) dir=$2 ;;
    *) exit 2 ;;
esac
paths=()
while read -r study modes blocks;do
    case $study in \#*|"") continue ;; esac
    for name in $blocks;do
        [[ $name =~ ^[a-z0-9-]+$ ]]
        paths+=("$dir/$name/image.txt")
    done
done <"$p/studies.txt"
if (( $# == 0 ));then
    imgs=()
    while read -r v;do
        [[ $v =~ ^[a-z0-9-]+$ ]]
        imgs+=("$b/$v")
    done < <(sed -n 's/^variant=\([^ ]*\) .*/\1/p' "${paths[@]}" | sort -u)
    table=$(mktemp "$b/layout.XXXXXX")
    go run -buildvcs=false ./"$p/layout" "${imgs[@]}" >"$table"
    bash "$p/layout.sh" "$table" "$dir"
    cat "$table"
    exit
fi
awk '
 NR==FNR {
    if(FNR==1) {if(NF!=16 || $1!="variant")exit 1; next}
    if(NF!=16 || ($1 in crc) || length($2)!=8 || length($3)!=64 || length($15)!=64 ||
       $16=="unknown" || $14<=0 || $14>$4 || $4+$5+$6+$7!=$8 || $8+32768!=$9 ||
       $9+$10!=83886080 || $11!=309012032 || $9+$10+$11+$12!=394264576 ||
       $4+$13!=8388608)exit 1
    crc[$1]="crc=" $2
    image[$1]="kernel_bytes=" $4 " sha256=" $3
    next
 }
 FNR==1 {meta=""; count++}
 /^kernel_bytes=/ {if(meta!="")exit 1;meta=$0}
 /^variant=/ {
    v=substr($1,9)
    if(!(v in image) || meta!=image[v] || crc[v]!=$2 || done[FILENAME]++)exit 1
    used[v]++
    n++
 }
 END{if(!n || count!=n)exit 1;for(v in crc)if(!used[v])exit 1}
' "$1" "${paths[@]}"

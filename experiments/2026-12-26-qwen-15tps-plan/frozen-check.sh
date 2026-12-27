#!/bin/bash
# Each final/long block and both development passes must use the frozen image.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
lock=$p/tables/frozen.tsv
awk -F '\t' '
  NR==1{if($1!="variant")exit 1;next}
  NF!=6 || length($2)!=8 || $3<=0 || $3>8388608 || length($4)!=64 || $5!="a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf"{exit 1}
  NR==2 && ($1!="old" || $2!="616d01b8" || $6!="-"){exit 1}
  NR==3 && ($1=="old" || $2=="616d01b8" || $1!~/^[a-z0-9-]+$/ || $6!~/^qwen-/){exit 1}
  END{if(NR!=3)exit 1}
' "$lock"
if (( $# == 0 ));then echo "supply image.txt paths" >&2;exit 1;fi
for file in "$@"; do
    awk -F '\t' '
        NR==FNR {if(NR>1){crc[$1]=$2;expected[$1]="kernel_bytes=" $3 " sha256=" $4}next}
        /^kernel_bytes=/ { image=$0;images++ }
        /^variant=/ {
            split($0,f," ");v=substr(f[1],9)
            if(!(v in crc) || f[2]!="crc=" crc[v] || image!=expected[v])exit 1
            meta++
        }
        END{if(images!=1 || meta!=1)exit 1}
    ' "$lock" "$file" || { echo "firmware mismatch: $file" >&2;exit 1; }
done

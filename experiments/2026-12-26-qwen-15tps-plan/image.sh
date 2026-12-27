#!/bin/bash
# Verify code contents using the previous study's independent scanner. The
# attention kernels are named qwenattn*, the matrix kernels gemv4qwen*.
set -euo pipefail
cd "$(dirname "$0")/../.."
b=build/qwen-goal
d=experiments/2026-12-25-qwen-ffn-redesign
mkdir -p "$b"
# Concurrent submitters must not replace one another's scanner or source.
scan=$(mktemp -d "$b/scanner.XXXXXX")
trap 'rm -f "$scan/scan-image.go" "$scan/scan-image"; rmdir "$scan"' EXIT
sed '/^func code(name string) \[\]byte {/a\
    prefix:="gemv4qwen"; if strings.HasPrefix(name,"attn"){prefix="qwen"}
s/"gemv4qwen"+name/prefix+name/
s|src := file(filepath.Join("ja/sarashina", prefix+name+".inc"))|dir:="ja/sarashina"; if name=="sweep"{dir="experiments/2026-12-26-qwen-15tps-plan";prefix=""}; src:=file(filepath.Join(dir,prefix+name+".inc"))|' "$d/image/main.go" > "$scan/scan-image.go"
grep -q 'prefix+name' "$scan/scan-image.go"
grep -q 'name=="sweep"' "$scan/scan-image.go"
go build -buildvcs=false -o "$scan/scan-image" "$scan/scan-image.go"
for name in "$@"; do
    [[ $name =~ ^[a-z0-9-]+$ ]]
    image="$b/$name/boot/kernel.img"
    programs=(fold1 spanpair spanquad edge2)
    if [[ $name == sweep ]]; then programs+=(sweep); fi
    features=,
    if [[ $name == old ]];then
        if [[ ! -f $image ]];then image=build/qwen-trio-penalty/boot/kernel.img;fi
        echo "3ca221d677d151b4799661b774d074a028d51b2ed8021bc0bcc73d15ab958926  $image" | shasum -a 256 -c - >&2
    else
        features+="$(cat "$b/$name/features.txt"),"
    fi
    if [[ "$features" == *,qwen-cluster*,* ]];then
        programs=(fold1 clusterpair clusterquad edge2 cluster1)
    elif [[ "$features" == *,qwen-dual1,* ]]; then programs+=(dual1)
    elif [[ "$features" == *,qwen-dual4,* ]]; then programs+=(dual4)
    elif [[ "$features" == *,qwen-condense,* ]]; then programs+=(condense)
    elif [[ "$features" == *,qwen-alternate,* ]]; then programs+=(alternate)
    elif [[ "$features" == *,qwen-halves,* ]]; then programs+=(halves)
    else programs+=(span1); fi
    if [[ "$features" == *,qwen-chain-down,* ]]; then programs+=(chaindown)
    elif [[ "$features" == *,qwen-warm-down,* ]]; then programs+=(warm2)
    else programs+=(fold2); fi
    if [[ "$features" == *,qwen-prefix*,* ]]; then programs+=(startdown resumedown); fi
    if [[ "$features" == *,qwen-solo*,* ]]; then programs+=(firstdown lastdown); fi
    if [[ "$features" == *,qwen-fringe,* ]]; then programs+=(edge1); fi
    if [[ "$features" == *,qwen-ahead8,* ]]; then programs+=(ahead8); fi
    if [[ "$features" == *,qwen-hint32,* ]]; then programs+=(hint32); fi
    if [[ "$features" == *,qwen-hint64,* ]]; then programs+=(hint64); fi
    if [[ "$features" == *,qwen-cluster*,* ]]; then programs+=(cluster2)
    elif [[ "$features" == *,qwen-alternate2,* ]]; then programs+=(alternate2)
    elif [[ "$features" == *,qwen-halves2,* ]]; then programs+=(halves2)
    elif [[ "$features" == *,qwen-warm-wide,* ]]; then programs+=(spanwarm)
    elif [[ "$features" == *,qwen-warm-line,* ]]; then programs+=(linewarm)
    elif [[ "$features" == *,qwen-chain-gate,* ]]; then programs+=(chaingate); else programs+=(span2); fi
    if [[ "$features" == *,qwen-fold-qkv,* ]]; then programs+=(foldsix); else programs+=(sixloop); fi
    if [[ "$features" == *,qwen-lex,* ]]; then
        programs+=(lex1 lex2 lexrank1 lexrank2 lexpair lexquad gather)
    fi
    if [[ "$features" == *,qwen-kv-burst,* ]]; then programs+=(attnkvburst)
    elif [[ "$features" == *,qwen-kv-pair,* ]]; then programs+=(attnkvpair)
    elif [[ "$features" == *,qwen-cover,* ]]; then
        if [[ "$features" == *,qwen-rotate,* ]]; then programs+=(attnflowkv)
        elif [[ "$features" == *,qwen-stable-trio,* ]]; then programs+=(attncover3)
        else programs+=(attncover); fi
    elif [[ "$features" == *,qwen-rotate,* ]]; then
        if [[ "$features" == *,qwen-stable-duo,* ]];then programs+=(attnsteady); else programs+=(attnrotate); fi
    elif [[ "$features" == *,qwen-stable-duo,* ]]; then programs+=(attnstable)
    elif [[ "$features" == *,qwen-stable-trio,* ]]; then programs+=(attnstable3)
    else programs+=(attntrio);fi
    case $name in
        leadback|unrolled)
            cmp "$b/$name/test-tree/ja/sarashina/gemv4qwenspan1.inc" experiments/2026-12-26-ffn-single/gemv4qwenleadbranch.inc ;;
    esac
    case $name in
        shortback|unrolled|shortmix)
            cmp "$b/$name/test-tree/ja/sarashina/gemv4qwenspan2.inc" experiments/2026-12-26-ffn-issue/gemv4qwenshortback.inc ;;
    esac
    case $name in
        leadback|shortback|unrolled|shortmix)
            crc=$(base=$PWD;cd "$b/$name/test-tree"; "$base/$scan/scan-image" "$base/$image" "${programs[@]}") ;;
        *) crc=$("$scan/scan-image" "$image" "${programs[@]}") ;;
    esac
    echo "$crc"
done

#!/bin/bash
# Explicit USB test. The boot SD is never updated. No force/recovery/reset.
set -euo pipefail
export LC_ALL=C
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
b=build/qwen-goal
t=experiments/2026-12-25-qwen-trio-penalty
client=./build/pillm

collect_file() {
    local src=$1 dest="$2/${1##*/}" tmp
    if [[ -e $dest ]]; then
        cmp "$src" "$dest"
    else
        tmp=$(mktemp "$2/.copy.XXXXXX")
        cp "$src" "$tmp"
        mv "$tmp" "$dest"
    fi
}

# Only the worker opens USB. Keep the job ID for a new waiter if the
# original client exits, times out, or submitted while the worker was off.
collect() {
    local out=$1 id name result file
    id=$(cat "$out/queue.id")
    name=$(sed -n 's/^variant=\([a-z0-9-]*\) .*/\1/p' "$out/image.txt")
    [[ $id =~ ^[0-9]+$ && $name =~ ^[a-z0-9-]+$ ]]
    result=$("$client" queue wait "$id")
    tail -2 "$out/image.txt" | cmp - "$result/$name/image.txt"
    # The next study may use after.txt as its completion check. Publish
    # that file last. Never let an interrupted copy become a reference.
    for file in "$result/$name/"*; do
        [[ ${file##*/} != image.txt ]] || continue
        [[ ${file##*/} != after.txt ]] || continue
        collect_file "$file" "$out"
    done
    collect_file "$result/$name/after.txt" "$out"
    test -s "$out/after.txt"
    printf 'job=%s results=%s\n' "$id" "$out"
}
if [[ ${1:-} == --collect ]]; then collect "${2:?output directory}"; exit; fi
prepare=0
if [[ ${1:-} == --prepare ]]; then prepare=1; shift; fi
name=${1:?variant}
stage=${2:?load dev check long or final}
order=${3:?A D AD or DA}
pass=${4:?pass number}
out=${5:?fresh output directory}
[[ $name =~ ^[a-z0-9-]+$ && $order =~ ^(A|D|AD|DA)$ && $pass =~ ^[1-4]$ ]]
limit=256
case $stage in
  load) count=0 ;;
  dev) input="$t/dev.txt"; count=4 ;;
  check) input="$t/heldout.txt"; count=8 ;;
  long) input="$t/heldout.txt"; count=2; limit=512 ;;
  final) input="$p/heldout.txt"; count=12; shasum -a 256 -c "$p/heldout.sha256" ;;
  *) exit 2 ;;
esac
image="$b/$name/boot/kernel.img"
if [[ $name == old && ! -f $image ]]; then
    image=build/qwen-trio-penalty/boot/kernel.img
fi
test -s "$image"
mkdir -p "$b"
mkdir "$out"
features=,
if [[ "$name" != old ]]; then features+="$(cat "$b/$name/features.txt"),"; fi
crc=$(bash "$p/image.sh" "$name" 2> "$out/image.txt")
# These old lab images passed CPU-only QEMU checks but had a faulty
# combined single/pair launch. Keep their logs, never send them to V3D.
case $crc in
  2030f646|4bfda0f7|90aa6cd9|8d283ebd|5a1c08e1|b2b5f6d4)
    echo "obsolete combined dispatch ($crc), use the corrected builds in plans.sh" >&2
    exit 1 ;;
esac
if [[ "$name" != old && "$name" != profile ]]; then
    for k in 1.00 1.20; do
        grep -q "image=$crc model=be34a60c layout=qw41" "$p/sim/$name-ones-$k.log"
    done
fi
echo "variant=$name crc=$crc stage=$stage pass=$pass order=$order" | tee -a "$out/image.txt"
if [[ "$stage" == final || "$stage" == long ]]; then
    bash "$p/frozen-check.sh" "$out/image.txt"
fi
sha=$(sed -n 's/^kernel_bytes=[0-9]* sha256=//p' "$out/image.txt")
[[ $sha =~ ^[a-f0-9]{64}$ ]]
for ((i=0;i<count;i++)); do
    q=$(( (i + 3*(pass-1))%count+1 ))
    if [[ $stage == long ]]; then q=$((4*q)); fi
    prompt=$(sed -n "${q}p" "$input")
    test -n "$prompt"
    for ((j=0;j<${#order};j++)); do
        k=$(( (j+i)%${#order} ))
        opt=${order:k:1}
        ref=
        case $stage in
          dev) ref="$t/device/dev/$q-$opt.log" ;;
          check) ref="$t/device/check1/$q-$opt.log" ;;
          final|long)
            # A pass-one control precedes each challenger. Disallow
            # choosing the challenger itself as a reference.
            if [[ $name != old || $pass != 1 ]]; then
                if [[ $stage == long ]];then
                    base=long1-old
                elif [[ $opt == A ]];then
                    base=final1-1
                else
                    base=final1-2
                fi
                dir="$(dirname "$out")/$base"
                grep -q "^variant=old crc=616d01b8 stage=$stage pass=1 order=$opt$" "$dir/image.txt"
                test -s "$dir/after.txt"
                ref="$dir/$q-$opt.log"
            fi ;;
        esac
        if [[ -n "$ref" ]]; then test -s "$ref"; fi
        printf '%s\0%s\0%s\0' "$q-$opt" "$prompt" "$ref"
    done
done | go run -buildvcs=false "$p/board-job.go" "$name" "$stage" "$order" "$pass" \
    "$image" "$sha" "$features" "$limit" "$count" > "$out/job.json"
if (( prepare )); then exit 0; fi
uuidgen > "$out/queue.key"
"$client" queue submit --key "$(cat "$out/queue.key")" "$out/job.json" > "$out/queue.id"
echo "queue job $(cat "$out/queue.id") — resume with bash $p/board.sh --collect $out" >&2
collect "$out"

#!/bin/bash
# Explicit USB test. The boot SD is never updated. No force/recovery/reset.
set -euo pipefail
export LC_ALL=C
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
b=build/qwen-goal
t=experiments/2026-12-25-qwen-trio-penalty
ten=experiments/2026-12-25-qwen-10tps
client=./build/pillm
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
go build -buildvcs=false -o "$b/compare" "$ten/compare.go"
mkdir "$out"
exec 3>"$out/order.txt"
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
status() {
    "$client" dev status | tee "$out/$1.txt"
    grep -Eq '^source=ram image_crc='"$crc"' model_bytes=309012032 model_crc=be34a60c valid=true phase=idle ' "$out/$1.txt"
    grep -q '^model=Qwen2.5-Coder-0.5B-Instruct context=4096 kv=BF16 ' "$out/$1.txt"
    grep -q '^mode=Y .*layout=qw41' "$out/$1.txt"
    grep -qx 'greedy_penalty=true' "$out/$1.txt"
    if [[ $1 != current ]]; then grep -q '^mode=Y gpu_checked=true ' "$out/$1.txt"; fi
}
"$client" dev status | tee "$out/source.txt"
grep -q ' phase=idle ' "$out/source.txt"
args=("$image")
if ! grep -q ' model_bytes=309012032 model_crc=be34a60c valid=true ' "$out/source.txt"; then
    args+=(build/qwen/boot/model.sfm)
fi
if [[ "$stage" == final ]];then
    # A fresh model transfer after a power loss must happen outside the trial.
    [[ ${#args[@]} == 1 ]]
fi
if [[ "$stage" == final || "$stage" == long ]];then
    bash "$p/frozen-check.sh" "$out/image.txt"
fi
# Keep each final block an independent boot measurement even when
# consecutive settings use identical firmware. Reuse the model in RAM.
if [[ "$stage" != final ]]; then args=(--if-changed "${args[@]}"); fi
"$client" dev plan "${args[@]}" 2>&1 | tee "$out/plan.log"
"$client" dev run "${args[@]}" 2>&1 | tee "$out/boot.log"
if [[ "$stage" == final ]];then
    grep -qx 'RAM ready' "$out/boot.log"
    grep -qx 'model reused, 0 bytes sent' "$out/boot.log"
    grep -Eq '^kernel bytes=[1-9][0-9]* resume=0$' "$out/boot.log"
fi
status current
"$client" dev ask --qwen --trace --length 2 1 > "$out/warm.log" 2>&1
status before
# Seconds between independent requests, outside of the timed inference.
# The end-of-request temperature and power limits still apply to all modes.
pause_seconds() {
    local t=$1 wait=0
    if [[ $stage == long ]]; then
        if (( t>=75000 )); then wait=110
        elif (( t>=72000 )); then wait=75
        else wait=45; fi
    elif [[ $stage == final || ${QWEN_METERING:-0} == 1 ]]; then
        if (( t>=77000 )); then wait=45
        elif (( t>=75000 )); then wait=30
        elif (( t>=72000 )); then wait=18; fi
    elif (( t>=77000 )); then wait=30
    elif (( t>=75000 )); then wait=18; fi
    printf '%d\n' "$wait"
}
cool() {
    local delay
    delay=$(pause_seconds "$1")
    if (( delay>0 )); then sleep "$delay"; fi
}
validate() {
    if [[ "$features" == *,qwen-clean-only,* ]]; then
        grep -Eq '^STATS .* publish_modes=1( |$)' "$1"
    fi
    awk -v setting="$2" -v len="$3" '
    /^PREFIX |^FAULT |^ERROR / {exit 2}
    /^STATS / {
      for (i=2;i<=NF;i++){split($i,t,"="); v[t[1]]=t[2]+0}
      if (!("flags" in v) || v["flags"] || !("boost_error" in v) || v["boost_error"] || v["temp_mc"]<=0 || v["temp_mc"]>=79000 ||
          v["run_arm"]<999995000 || v["run_arm"]>1000005000 || v["end_arm"]<999995000 || v["end_arm"]>1000005000 ||
          v["idle_arm"]<699995000 || v["idle_arm"]>700005000 || v["v3d"]<299995000 || v["v3d"]>300005000 ||
          v["tokens"]<2 || !v["decode_us"] || v["tokens"]>len || (!v["eos"] && v["tokens"]<len) ||
          v["repeat_x100"]!=(setting=="A"?100:120) || v["repeat_n"]!=(setting=="A"?1:4)) exit 3
      n++
    }
    /^RESULT /{r++}
    END{if(n!=1 || r!=1)exit 4; print v["temp_mc"]}' "$1"
}
temp=$(validate "$out/warm.log" A 2)
cool "$temp"
for ((i=0;i<count;i++)); do
    q=$(( (i + 3*(pass-1))%count+1 ))
    if [[ $stage == long ]]; then q=$((4*q)); fi
    prompt=$(sed -n "${q}p" "$input")
    test -n "$prompt"
    for ((j=0;j<${#order};j++)); do
        k=$(( (j+i)%${#order} ))
        opt=${order:k:1}
        flags=()
        if [[ $opt == D ]]; then flags=(--repeat-penalty=1.20 --repeat-ngram=4); fi
        log="$out/$q-$opt.log"
        echo "$q-$opt" >&3
        "$client" dev ask --qwen --trace --length "$limit" ${flags[@]+"${flags[@]}"} -- "$prompt" </dev/null > "$log" 2>&1
        temp=$(validate "$log" "$opt" "$limit")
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
        if [[ -n "$ref" ]]; then
            "$b/compare" -strict "$ref" "$log" > "$out/$q-$opt.check" 2>&1 || {
                cat "$out/$q-$opt.check"; exit 5; }
        fi
        awk -v n="$name/$stage/$pass/$q/$opt" '/^STATS /{for(i=2;i<=NF;i++){split($i,t,"=");v[t[1]]=t[2]+0}
           printf "%s tokens=%d speed=%.5f temp=%.1f hit=%d/%d\n",n,v["tokens"],1e6*(v["tokens"]-1)/v["decode_us"],v["temp_mc"]/1000,v["verified"],v["proposed"]}' "$log"
        cool "$temp"
    done
done
status after

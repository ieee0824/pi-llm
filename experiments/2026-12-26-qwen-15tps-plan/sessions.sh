#!/bin/bash
# Exercise the tuned client against candidate kernels without replacing
# the public preset or using the device. Keep a fresh directory per session.
set -euo pipefail
cd "$(dirname "$0")/../.."
b="$PWD/build/qwen-goal"
model="$PWD/build/qwen/boot/model.sfm"
tmp=$(mktemp -d "$b/sessions.XXXXXX")
echo "test output: $tmp"
go test -buildvcs=false -c -o "$tmp/chat.test" ./cmd/pillm
if (( $#==0 ));then set -- joinpass joinpassr joinadd joinaddr jointurn jointurnr;fi
for v in "$@";do
    [[ $v =~ ^[a-z0-9-]+$ ]]
    image="$b/$v/boot/kernel.img"
    test -s "$image"
    dest="$tmp/$v/build/qwen-trio-tuned/boot"
    mkdir -p "$tmp/$v/cmd/pillm" "$dest"
    ln -s "$model" "$dest/model.sfm"
    ln -s "$image" "$dest/kernel.img"
    (
        cd "$tmp/$v/cmd/pillm"
        QWEN_SIM_TEST=tuned "$tmp/chat.test" -test.v -test.timeout=14m -test.run='^TestQwenSim$'
    ) > "$tmp/$v.log" 2>&1 || { tail -20 "$tmp/$v.log" >&2; exit 1; }
    grep -qx 'PASS' "$tmp/$v.log"
    echo "$v $(grep -o 'image=[0-9a-f]* model=be34a60c layout=qw41' "$tmp/$v.log" | head -1) PASS"
done

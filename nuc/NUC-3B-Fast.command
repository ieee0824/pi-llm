#!/bin/bash
# Built with Qwen. Qwen2.5-Coder-3B-Instruct / Qwen Research License.
# This launcher never modifies the firmware or host network configuration.
set -euo pipefail
cd "$(dirname "$0")/.."
model=build/nuc/qwen-3b/boot/model.sfm
client=./build/pillm
gpu4=0
fast=0
if [[ "${1-}" == --gpu4 ]]; then
    gpu4=1
    shift
    if [[ -x ./build/nuc/igpu-generate/pillm ]]; then
        client=./build/nuc/igpu-generate/pillm
    fi
elif [[ "${1-}" == --cpu-fast ]]; then
    fast=1
    shift
    if [[ -x ./build/nuc/3b-body-pair/pillm && ( ! -x "$client" || ./build/nuc/3b-body-pair/pillm -nt "$client" ) ]]; then
        client=./build/nuc/3b-body-pair/pillm
    fi
fi
port=zswap
tuning=(--port zswap --draft 3:40:dep-80-70-70)
if [[ "$fast" == 1 ]]; then
    port=znext
    # The Go profile owns the matching mode, thresholds and proposal heads.
    tuning=(--cpu-fast)
fi
attention=soft
swiglu=wide
link=(nuc listen --ram --addr 10.0.2.100:24041 --peer 10.0.2.15)
check_image() {
    if [[ ! -r "$model" ]]; then
        echo '3Bのモデルがありません。外付けSSD「Cache」とモデルのパスを確認してください。' >&2
        return 1
    fi
    printf '%s  %s\n' b8d9a64357de5a2f39d398cad24d84077a937b0061f1f963c0cc0bde12af07b7 "$model" | shasum -a 256 -c -
}
case "$gpu4,$#,${1-}" in
    ?,0,|?,1,--code|0,1,--check) ;;
    0,1,--help) printf '%s\n' 'NUC-3B-Fast.command [--cpu-fast | --gpu4] [--code]  または  --check' \
        '--cpu-fast は対応EFIでコード生成向けのCPU先読みを使用します。' \
        '--gpu4 は検査済みの3B常駐時のみ4入力の出力層をGPUと分担します。--code はコード専用、--check はMac側の検査のみ。'; exit 0 ;;
    *) echo '使い方　NUC-3B-Fast.command [--cpu-fast | --gpu4] [--code]  または  --check' >&2; exit 2 ;;
esac
if [[ ! -x "$client" ]]; then
    echo 'pi-llmのルートで make cli を実行してください。' >&2
    exit 1
fi
usage=$("$client" nuc listen --help 2>&1 || :)
if [[ "$usage" != *"$port"* || "$usage" != *3:P:dep-A-B-C* ||
      ( "$fast" == 1 && "$usage" != *-cpu-fast* ) ||
      ( "$gpu4" == 1 && ( "$usage" != *-four-groups* || "$usage" != *-resident-crc* ) ) ||
      "$usage" != *"check-$attention"* || "$usage" != *"check-$swiglu"* ||
      "$usage" != *pi-block-guide-avx2-pool4* ]]; then
    echo 'Macのクライアントに必要な設定がありません。この版のソースで make cli を実行してください。' >&2
    exit 1
fi
if [[ "${1-}" == --check ]]; then
    check_image
    exit 0
fi
printf '%s\n' 'Qwen2.5-Coder 3B  /  4スレッド  /  VNNI  /  先読み最大3個' \
    '直結LANでNUCを待っています。'
resident='MODEL QW41 1929527360 1ef377ed pi-block-guide-avx2-pool4'
if [[ "$usage" == *-resident-crc* && "${PILLM_LAN_STATUS-}" == "$resident" ]]; then
    state="NUC $resident"
elif ! state=$("$client" "${link[@]}" --ping --timeout 10m 2>&1); then
    printf '%s\n' "$state" >&2
    exit 1
fi
unset PILLM_LAN_STATUS
if [[ "$gpu4" == 1 ]]; then
    if [[ "$state" != *"NUC $resident"* ]]; then
        echo 'GPU実験用の3Bが準備されていません。モデルの転送は行いません。' >&2
        exit 1
    fi
    set -- "$@" --four-groups 640
fi
case "$state" in
    *'NUC MODEL QW41 1929527360 1ef377ed '*)
        echo 'RAMにある3Bを使います。'
        if [[ "$usage" == *-resident-crc* && "$state" == *"NUC $resident"* ]]; then
            set -- "$@" --resident-crc 1ef377ed
        fi ;;
    *'NUC MODEL none '*) check_image; echo '3BをLANで転送します。'; set -- "$@" --model "$model" ;;
    *) printf '%s\n' "$state" '別のモデルが動いているため、そのまま切断しました。' >&2; exit 1 ;;
esac
printf '%s\n' '1行ずつ独立した質問を入力します。上限は192予測です。' \
    'モデルを保持したまま切断するには /detach を入力してください。'
exec "$client" "${link[@]}" --kernel pi-block-guide-avx2-pool4 "${tuning[@]}" \
    --attention "$attention" --swiglu "$swiglu" --length 192 --reuse --timing --timeout 2h "$@"

#!/bin/bash
# Built with Qwen. CPU inference only. Never selects a file from network input.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"
digest=034fefac788be38c09c65710205faa9d2c0ae83681a52890febf079976e6e6a5
app="$HOME/Library/Application Support/pi-llm/firmware/$digest.efi"
if [[ ! -f "$app" ]]; then
    app=build/nuc/swiglu/guest/EFI/BOOT/BOOTX64.EFI
fi
case "$#,${1-}" in
    0,|1,--code) ;;
    1,--check)
        python3 -I -B nuc/lanboot/serve.py check "$app" --sha256 "$digest"
        exec ./nuc/NUC-3B-Fast.command --check ;;
    1,--help)
        echo 'NUC-LAN.command [--code|--check]　PILLMを挿したまま起動・再接続。--code はコード用、--check はMacの確認だけ。'
        exit 0 ;;
    *) echo '使い方　NUC-LAN.command [--code|--check]' >&2; exit 2 ;;
esac
if [[ ! -x ./build/pillm ]]; then
    echo 'pi-llmのルートで make cli を実行してください。' >&2
    exit 1
fi
printf '%s\n' 'NUCを待っています。初回や電源を切った後は、F10でPILLMを選んでください。' \
    'USBは挿したままで使えます。待ち受けを中止するには Ctrl+C を押してください。'
reply=$(python3 -I -B nuc/lanboot/serve.py serve "$app" --sha256 "$digest" --resume)
case "$reply" in
    'MODEL '*) echo '起動済みのNUCに再接続します。' ;;
    *) printf '%s\n' "$reply" ;;
esac
export PILLM_LAN_STATUS="$reply"
exec ./nuc/NUC-3B-Fast.command "$@"

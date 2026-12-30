#!/bin/bash
# Connect to the Qwen4 guest already running on the private cable. Never
# upload a model, change firmware, reset the NUC, or run a generated program.
set -euo pipefail
cd "$(dirname "$0")/.."
exp=experiments/2026-12-29-nuc-qwen-moe
if [[ ${1-} != --status && ${1-} != --clear-prefix && ${1-} != --help && ${1-} != -h && ! -x build/nuc/qwen-moe/reference ]]; then
    printf '%s\n' 'Mac用の語彙処理プログラムがありません。nuc/QWEN4.md の手順で準備してください。' >&2
    exit 1
fi
exec python3 -I -B "$exp/terminal.py" "$@"

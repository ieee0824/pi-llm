#!/bin/bash
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
exec python3 -I -B "$root/experiments/2026-12-29-nuc-qwen-moe/opencode_nuc.py" "$@"

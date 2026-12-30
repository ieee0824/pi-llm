#!/bin/bash
set -eu
cd "$(dirname "$0")/.."
exec python3 -I -B experiments/2026-12-29-nuc-qwen-moe/opencode_nuc.py --serve

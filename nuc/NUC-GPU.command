#!/bin/bash
# The default operation only checks a running GPU session and detaches.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"
case "${1:-}" in
    --restart|--restart-status) exec python3 -I -B nuc/lanboot/restart.py "$@" ;;
esac
exec python3 -I -B experiments/2026-12-29-nuc-igpu-session/control.py "$@"

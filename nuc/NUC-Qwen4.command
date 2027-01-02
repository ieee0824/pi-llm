#!/bin/bash
set -euo pipefail
exec "$(dirname "$0")/q4" terminal "$@"

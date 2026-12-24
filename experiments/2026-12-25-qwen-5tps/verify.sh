#!/bin/bash
# Offline validation, run at the repository root. Never opens the serial port.
set -euo pipefail
d=experiments/2026-12-25-qwen-5tps
a=experiments/2026-12-24-qwen-coder-zero
go run "$d/report.go" -confirm "$d/base.log" "$d/final.log"
go run "$d/report.go" -strict "$d/base-pair.log" "$d/final-pair.log"
go run "$d/report.go" -strict "$d/base-long.log" "$d/final-long.log"
go run "$d/report.go" -strict "$a/pi-sample42.log" "$d/final-sample42.log"
go run "$d/report.go" -strict "$d/profile.log" "$d/borrow.log" "$d/y1-again.log" "$d/restore.log"
go run "$d/report.go" -strict "$d/base-512.log" "$d/final-512.log"

# The continuation may hit EOS before the 512 prediction limit.
awk '/^STATS / { if ($2 != "tokens=512" && $3 != "eos=1") exit 1 }' "$d/final-512.log"
first256() {
    awk '/^INPUT / {print} /^TOKEN / && $2 <= 256 {print $2, $3, $4, $5, $6}' "$1"
}
diff -u <(first256 "$d/final-long.log") <(first256 "$d/final-512.log")
echo "512 run: prompt and first 256 selections, runners and both scores verified"

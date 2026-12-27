#!/bin/bash
# Begin and end with large QW41 current and small QW41 previous. Select the
# automatic 0.5B-only draft just by swapping, without transferring anything.
set -euo pipefail
log=${1:?new log directory required}
mkdir -p "$log"
exp=experiments/2026-12-27-nuc-coder-balance
for run in 1 2; do
    name="swap-speed-$run"
    test ! -e "$log/$name.trace"
    {
        echo /swap
        python3 -B "$exp/board.py" commands small fresh B "$run" | sed '/^\/detach$/d'
        echo /swap
        echo /status
        echo /detach
    } > "$log/$name.in"
    ./build/pillm nuc listen --addr 10.0.2.100:24041 --ram --reuse --code --timing --trace --timeout 4m \
        < "$log/$name.in" > "$log/$name.out" 2> "$log/$name.trace"
    grep -v '^PROGRESS ' "$log/$name.trace" > "$log/$name.log"
    grep -q '^> DETACHED$' "$log/$name.log"
    grep '^NUC MODEL' "$log/$name.log" | tail -1 | grep -Fx 'NUC MODEL QW41 965310528 100689bc pi-avx2-mp'
    grep '^NUC timing' "$log/$name.log" | tail -1
done

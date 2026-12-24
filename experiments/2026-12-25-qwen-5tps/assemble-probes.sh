#!/bin/bash
# Run in the disposable copy of 5612de58 after applying prototypes.patch.
set -euo pipefail
: "${VC4ASM:?set VC4ASM to the assembler executable}"
: "${VC4INC:?set VC4INC to the path of vc4.qinc}"
j=ja/sarashina
z=experiments/2026-12-25-qwen-5tps
for n in lanes pipe byte p4 b4 exact scan stripe stripepair stripequad compact compactpair compactquad tight dma; do
    "$VC4ASM" -V -C "$j/gemv4$n.inc" "$VC4INC" "$j/gemv4$n.qasm"
done
"$VC4ASM" -V -C "$z/stripes.inc" "$VC4INC" "$z/stripes.qasm"
go test -buildvcs=false -count=1 ./experiments/2026-12-23-sarashina-q4-gpu/qpu

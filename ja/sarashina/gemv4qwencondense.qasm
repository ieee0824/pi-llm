# One position, eight slots. Stage the 32 inputs plus the correction in
# the other buffer while the ARM waits for the paired raw projections.
.set EARLY_NORM, 1
.set FUSE, 1
.include "gemv4qwenspan1.qasm"

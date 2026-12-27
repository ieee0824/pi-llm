# 1152 projection rows, two positions. The six-slot totals include
# rb29, so retain the six-slot loop test and defer normalization.
.set FUSE, 1
.include "gemv4qwensixloop.qasm"

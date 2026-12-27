# Eight workers visit the raw suffix. Four enter directly at fold2.
.set CHAIN_MAIN, 1
.set WIDTH, 2
.include "qwenedge.qinc"
.include "gemv4qwenfold2.qasm"

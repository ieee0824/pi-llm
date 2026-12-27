# Joint raw gate/up suffix, followed by this worker's span2 gate rows.
.set CHAIN_MAIN, 1
.set WIDTH, 2
.include "qwenedge.qinc"
.include "gemv4qwenspan2.qasm"

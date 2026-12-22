# Two interleaved input positions. The 18th uniform is a single
# vector's output stride. The weight layout is unchanged.
.set PAIR_Q4, 1
.include "gemv4.qasm"

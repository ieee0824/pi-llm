# Each of the twelve workers reads 16 consecutive input elements ahead.
.set SPAN_WARM, 16
.include "gemv4qwenspan2.qasm"

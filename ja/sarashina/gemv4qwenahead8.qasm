# 4 slots x 16 rows, one input, 8 outstanding reads (4 on each TMU).
# The last group ends in a separate copy of word 3 with no new requests.
.set DUPLEX, 1
.set LAST_WORD_DRAIN, 1
.include "gemv4qwenflow1.qasm"

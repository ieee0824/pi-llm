# Four workers each start three independent chunks of the 768 rows.
.set START_DOWN, 1
.include "gemv4qwenissue2.qasm"

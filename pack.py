"""Build the vocabulary, prompt IDs and RoPE table for stories260K."""
import math
from tokenize_story import encode, vocabulary
import sys

vocab, _ = vocabulary()
tokens = encode(sys.argv[1])
print(
    "static const int prompt[] = {" + ",".join(map(str, [1] + tokens)) + "};")
print("static const char piece[512][9] = {")
for i, piece_bytes in enumerate(vocab):
    if 3 <= i < 259:
        piece_bytes = bytes([i-3])
    print("{" + ",".join(str(b) for b in piece_bytes) + "},")
print("};\nstatic const float rope[512][8] = {")
for p in range(512):
    values = [fn(p / (10**j)) for j in range(4) for fn in (math.cos, math.sin)]
    print("{" + ",".join(map(str, values)) + "},")
print("};")

"""Recreate the 256 validation stories deterministically without MLX."""
import random
import struct
import sys
from codec import WM_IDS
from wm_corpus import expanded

if "--ten" in sys.argv:
    from ten_corpus import corpus
    from ten_codec import encode
    texts = corpus()
else:
    texts = sorted(set(expanded()))
    random.Random(42).shuffle(texts)
    def encode(text):
        return [WM_IDS[c] for c in text]
for text in texts[:256]:
    tokens = encode(text) + [2]
    sys.stdout.buffer.write(struct.pack(f"<{len(tokens)}H", *tokens))

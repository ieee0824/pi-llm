"""Shared stories260K tokenizer for the ROM builder and USB client."""
import struct
from pathlib import Path


def vocabulary():
    with (Path(__file__).parent / "build/tok512.bin").open("rb") as f:
        f.read(4)
        vocab, scores = [], []
        for _ in range(512):
            score, size = struct.unpack("<fi", f.read(8))
            scores.append(score)
            vocab.append(f.read(size))
    return vocab, scores


def encode(text):
    if not text.isascii() or not text.isprintable():
        raise ValueError("英語の書き出しを半角の表示可能なASCII文字で入力してください。")
    if len(text) > 127 * 7:
        raise ValueError("書き出しが長すぎます。上限は127トークンです。")
    vocab, scores = vocabulary()
    ids = {piece: i for i, piece in enumerate(vocab) if i >= 259}
    tokens = [ids.get(bytes([b]), b + 3) for b in b" " + text.encode("ascii")] if text else []
    while True:
        pairs = (ids.get(vocab[a] + vocab[b]) for a, b in zip(tokens, tokens[1:]))
        best = max(((scores[t], -i, t) for i, t in enumerate(pairs) if t is not None),
                   default=None)
        if best is None:
            break
        _, neg, token = best
        tokens[-neg:2-neg] = [token]
    if len(tokens) > 127:
        raise ValueError(f"書き出しは127トークンまでです（入力は{len(tokens)}トークン）。")
    return tokens

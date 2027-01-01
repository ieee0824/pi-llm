"""Exercise the draft converter with a one-layer, eight-token BF16 checkpoint."""
import json
import math
from pathlib import Path
import runpy
import struct
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import convert_coder

# Exercise the binary layout with the existing, independent GGUF reader.
Reader = runpy.run_path(str(Path(__file__).resolve().parents[1]
                            / "2026-12-29-nuc-qwen-moe/layout.py"))["Reader"]


class ConvertTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.source = Path(temp.name)
        self.output = self.source / "draft.gguf"
        self.config = dict(model_type="qwen2", tie_word_embeddings=True, vocab_size=8,
                           bos_token_id=3, eos_token_id=5, hidden_size=4, intermediate_size=6,
                           num_attention_heads=2, num_key_value_heads=1, num_hidden_layers=1,
                           max_position_embeddings=128, rope_theta=1e6, rms_norm_eps=1e-6)
        self.tokenizer = dict(
            model=dict(type="BPE", vocab={"Ġ": 0, "a": 1, "Ġa": 2}, merges=["Ġ a"]),
            added_tokens=[dict(id=i, content=t, special=True) for i, t in enumerate(
                ("<|endoftext|>", "<|im_start|>", "<|im_end|>"), 3)])
        self.header = {}
        self.payload = bytearray()
        self.expected = {}
        # Reverse order to catch accidental reads in descriptor creation order.
        for hf, gg, shape in reversed(list(convert_coder.expected(self.config))):
            start = len(self.payload)
            values = [0xbf80 + start + i for i in range(math.prod(shape))]
            self.payload.extend(struct.pack(f"<{len(values)}H", *values))
            self.header[hf] = dict(dtype="BF16", shape=shape, data_offsets=[start, len(self.payload)])
            if len(shape) == 1:
                self.expected[gg] = struct.pack(f"<{len(values)}I", *(v << 16 for v in values))
            else:
                self.expected[gg] = self.payload[start:]

    def convert(self):
        for name, value in (("config", self.config), ("tokenizer", self.tokenizer),
                            ("tokenizer_config", {"chat_template": "fixture"})):
            (self.source / f"{name}.json").write_text(json.dumps(value))
        header = json.dumps(self.header).encode()
        (self.source / "model.safetensors").write_bytes(
            struct.pack("<Q", len(header)) + header + self.payload)
        convert_coder.convert(self.source, self.output)

    def test_layout(self):
        self.convert()
        data = self.output.read_bytes()
        reader = Reader(data)
        self.assertEqual(reader.read(8), b"GGUF\x03\0\0\0")
        count, fields = reader.num("Q"), reader.num("Q")
        meta = {reader.string(): reader.value(reader.num("I")) for _ in range(fields)}
        self.assertEqual(meta["general.architecture"], "qwen2")
        self.assertEqual(meta["general.file_type"], 32)
        self.assertEqual(meta["tokenizer.ggml.pre"], "qwen2")
        self.assertEqual(meta["tokenizer.ggml.tokens"][2], "Ġa")
        self.assertEqual(meta["tokenizer.ggml.merges"], ["Ġ a"])
        self.assertEqual(meta["tokenizer.ggml.token_type"], (1, 1, 1, 3, 3, 3, 5, 5))
        self.assertEqual(meta["tokenizer.chat_template"], "fixture")
        self.assertFalse(meta["tokenizer.ggml.add_bos_token"])
        self.assertEqual(count, 14)
        tensors = {}
        for _ in range(count):
            name = reader.string()
            shape = tuple(reader.num("Q") for _ in range(reader.num("I")))
            tensors[name] = (shape, reader.num("I"), reader.num("Q"))
        self.assertEqual(tensors["token_embd.weight"][:2], ((4, 8), 30))
        self.assertEqual(tensors["blk.0.attn_k.weight"][:2], ((4, 2), 30))
        self.assertEqual(tensors["blk.0.ffn_down.weight"][:2], ((6, 4), 30))
        self.assertEqual(tensors["blk.0.attn_v.bias"][:2], ((2,), 0))
        base = reader.pos + (-reader.pos % 32)
        cursor = 0
        for name, (_, _, offset) in tensors.items():
            self.assertEqual(offset, cursor)
            block = self.expected[name]
            self.assertEqual(data[base+offset:base+offset+len(block)], block)
            cursor += len(block)
            cursor += -cursor % 32
        self.assertEqual(base + cursor, len(data))

    def test_invalid_checkpoint(self):
        self.payload.pop()
        with self.assertRaisesRegex(ValueError, "file size"):
            self.convert()
        self.assertFalse(self.output.exists())

    def test_overlap(self):
        self.header["model.norm.weight"]["data_offsets"] = [0, 8]
        with self.assertRaisesRegex(ValueError, "overlap"):
            self.convert()
        self.assertFalse(self.output.exists())

    def test_duplicate_id(self):
        self.tokenizer["added_tokens"][0]["id"] = 2
        with self.assertRaisesRegex(ValueError, "added token ID"):
            self.convert()
        self.assertFalse(self.output.exists())

    def test_cleanup_and_no_clobber(self):
        with patch.object(convert_coder, "write_gguf", side_effect=OSError("write failed")):
            with self.assertRaisesRegex(OSError, "write failed"):
                self.convert()
        self.assertFalse(self.output.exists())
        self.output.write_bytes(b"original")
        with self.assertRaises(FileExistsError):
            self.convert()
        self.assertEqual(self.output.read_bytes(), b"original")


if __name__ == "__main__":
    unittest.main()

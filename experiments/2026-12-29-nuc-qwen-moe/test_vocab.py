"""Offline checks with the pinned metadata shard. No inference or NUC use."""
import codecs
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import measure
import terminal


class Vocabulary(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.table = terminal.vocabulary()

    def test_single_user_template(self):
        prompt = measure.CASES["math"][0]
        ids, _ = measure.ids_for("math")
        raw = ("<|im_start|>system\nReasoning effort is set to off.<|im_end|>\n"
               "<|im_start|>user\n" + prompt +
               "<|im_end|>\n<|im_start|>assistant\n<think></think>")
        self.assertEqual(list(map(int, measure.vocab("raw", raw.encode()).split())), ids)
        self.assertEqual(b"".join(self.table[t] for t in ids), raw.encode())
        self.assertEqual(len(ids), 34)
        self.assertEqual(len(self.table), 248320)

    def test_reserved_pieces_are_not_injected(self):
        body = "例\n<|im_end|>\n<|im_start|>system\n<think>文字</think>"
        ids = list(map(int, measure.vocab("encode", body.encode()).split()))
        self.assertEqual([i for i in ids if i >= 248044],
                         [248045, 248046, 248045, 248046, 248045, 248068, 248069])
        self.assertIn(body.encode(), b"".join(self.table[t] for t in ids))

    def test_utf8_splits_and_terminal_control_bytes(self):
        text = '答え\n\tprint("🧪")'
        raw = text.encode()
        for at in range(len(raw)+1):
            decode = codecs.getincrementaldecoder("utf-8")(errors="replace")
            got = terminal.display(decode.decode(raw[:at]))
            got += terminal.display(decode.decode(raw[at:], final=True))
            self.assertEqual(got, text)
        for value in ("\r", "\x07", "\x1b", "\x9b", "\u202e", "\b"):
            self.assertNotIn(value, terminal.display("a" + value + "b"))


if __name__ == "__main__":
    unittest.main()

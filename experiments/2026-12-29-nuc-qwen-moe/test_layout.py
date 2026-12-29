"""Exercise failure paths with synthetic metadata and no model files."""
from pathlib import Path
import struct
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
from layout import parse


def string(s):
    raw = s.encode()
    return struct.pack("<Q", len(raw)) + raw


def synthetic(part=2, count=3, tensors=(("one", 0, 0), ("two", 0, 32))):
    d = struct.pack("<4sIQQ", b"GGUF", 3, len(tensors), 3)
    for k, value in (("split.no", part-1), ("split.count", count), ("split.tensors.count", 882)):
        d += string(k) + struct.pack("<II", 4, value)
    for name, kind, offset in tensors:
        d += string(name) + struct.pack("<IQIQ", 1, 8, kind, offset)
    return d + b"\0" * (-len(d) % 32)


class Headers(unittest.TestCase):
    def test_minimal(self):
        d = synthetic()
        _, tensors = parse(d, 2, len(d)+64)
        self.assertEqual(tensors["two"].start, len(d)+32)

    def test_split(self):
        for d in [synthetic(part=1), synthetic(count=2)]:
            with self.assertRaisesRegex(ValueError, "split metadata"):
                parse(d, 2, len(d)+64)

    def test_bad_tensors(self):
        for tensor in (("one", 0, 32), ("two", 0, 0), ("two", 0, 64),
                       ("two", 0, 31), ("two", 0, 2**63), ("two", 99, 32), ("two", 12, 32)):
            with self.subTest(tensor=tensor), self.assertRaises(ValueError):
                d = synthetic(tensors=(("one", 0, 0), tensor))
                parse(d, 2, len(d)+64)

    def test_partial_file(self):
        d = synthetic()
        for prefix in (0, 4, 22, len(d)-16):
            with self.assertRaises(ValueError):
                parse(d[:prefix], 2, len(d)+64)
        with self.assertRaises(ValueError):
            parse(d, 2, len(d)+63)


if __name__ == "__main__":
    unittest.main()

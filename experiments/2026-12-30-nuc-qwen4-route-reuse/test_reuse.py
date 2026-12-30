"""Synthetic and corruption tests. No GGUF, live hardware or network."""
import hashlib
import io
from pathlib import Path
import struct
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
from extract import HELD, LABELS, N_LAYERS, parse_trace, verify
from reuse import BYTES, blocks, cost, decision, distribute, shuffled


def example(n):
    return tuple(tuple((pos*8+k) % 256 for k in range(8)) for pos in range(n))


def fixture():
    data, digest = io.BytesIO(), hashlib.sha256()
    for layer in range(N_LAYERS):
        for name, values in zip(LABELS, [list(range(8)), [1/8]*8], strict=True):
            raw = struct.pack("<8f", *values)
            digest.update(bytes([layer]) + raw)
            data.write(f"0 {name}-{layer} 8\n".encode() + raw)
    h = digest.hexdigest()
    row = dict(case="fixture", stats=dict(logits="x", routes=h), input=[1], tokens=[0])
    data.seek(0)
    return data, row


class Counts(unittest.TestCase):
    def test_unpadded(self):
        self.assertEqual([len(g) for g in blocks(range(11), 4)], [4, 4, 2, 1])
        self.assertEqual([len(g) for g in blocks(range(5), 2)], [2, 2, 1])
        self.assertEqual([len(g) for g in blocks(range(5), 1)], [1]*5)
        with self.assertRaises(ValueError):
            list(blocks(range(10), 3))

    def test_repeated(self):
        x = [example(1)*N_LAYERS]*4
        a, b, c = (cost(x, n) for n in (1, 2, 4))
        self.assertEqual(BYTES, 3*576*1024)
        self.assertEqual([r["reduction_pct"] for r in (a, b, c)], [0, 50, 75])
        self.assertEqual(c["paired_only_pct"], 50)
        self.assertEqual(c["lane_ratio"], 1)
        self.assertEqual(c["by_multiplicity"], [0, 0, 0, 320])
        self.assertEqual(shuffled(x), dict(low=75., median=75., high=75.))

    def test_disjoint_and_cross_pair(self):
        a, b, c, d = ((item,)*N_LAYERS for item in example(4))
        self.assertEqual(cost([a, b, c, d], 4)["saved_bytes"], 0)
        self.assertEqual(cost([a, b, a, b], 4)["paired_only_pct"], 50)
        self.assertEqual(cost([a, b, a, b], 2)["saved_bytes"], 0)
        self.assertEqual(cost([a, a, a], 4)["saved"], 320)
        self.assertEqual(cost([a, b, a, b], 4)["reads_per_layer"], [16]*N_LAYERS)
        self.assertEqual(cost([a, b], 2)["uniform_pct"], 100/64)

    def test_scatter_and_imbalance(self):
        h, jobs = distribute([tuple(range(8)), tuple(range(7)) + (8,)])
        self.assertEqual(h, {2:7, 1:2})
        self.assertEqual(sum(jobs), 16)
        with self.assertRaisesRegex(ValueError, "invalid expert"):
            distribute([(1, 1, 3, 4, 5, 6, 7, 8)])

    def test_bitwise_event_binding(self):
        stream, row = fixture()
        events = parse_trace(stream, 1)
        record = dict(case="fixture", **row["stats"], events=events)
        self.assertEqual(verify(record, row), [example(1)*N_LAYERS])
        events[0] = "0100" + events[0][4:]
        with self.assertRaisesRegex(ValueError, "route hash mismatch"):
            verify(record, row)
        with self.assertRaisesRegex(ValueError, "route order"):
            parse_trace(io.BytesIO(stream.getvalue()[1:]), 1)

    def test_split_threshold(self):
        def outcome(a, b):
            return decision({k:dict(quad=dict(reduction_pct=v))
                             for k, v in zip(HELD, (a, b), strict=True)})
        self.assertEqual(outcome(10, 11), "supported")
        self.assertEqual(outcome(11, 9.99), "uncertain")
        self.assertEqual(outcome(0, 5), "rejected")


if __name__ == "__main__":
    unittest.main()

"""Negative controls for CPU experiments. No model, socket or Rust build."""
import copy
import json
from pathlib import Path
import sys
import unittest

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import rivals


def load(name):
    folder = HERE / "runs" / name
    control = json.loads((folder / "control.json").read_bytes())
    rows = [json.loads(line) for line in (folder / "observations.jsonl").read_bytes().splitlines()]
    return control, rows


class ReceiptTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.control, cls.source = load("warmtx29")

    def setUp(self):
        self.rows = copy.deepcopy(self.source)

    def examine(self):
        return rivals.examine(iter(self.rows), self.control["stage"], self.control["modes"], False)

    def reject(self, reason):
        with self.assertRaisesRegex(ValueError, reason):
            self.examine()

    def test_unmodified(self):
        self.assertEqual(len(self.examine()), 4)

    def test_top_two_scores(self):
        # Mutate a single bit of the runner-up while preserving rank and text.
        fields = self.rows[1]["wire"][1].split()
        fields[4] = "%08x" % (int(fields[4], 16) ^ 1)
        self.rows[1]["wire"][1] = " ".join(fields)
        self.reject("score bits")

    def test_changed_prompt(self):
        self.rows[0]["wire"][0] += " 1234"
        self.reject("input")

    def test_fallback(self):
        stats = self.rows[0]["replies"]
        stats[0] = stats[0].rsplit(" ", 1)[0] + " 1"
        self.reject("fallback")

    def test_missing_restore(self):
        stats = self.rows[0]["replies"]
        fields = stats[1].split()
        fields[3] = str(int(fields[3]) - 1)
        stats[1] = " ".join(fields)
        self.reject("vector restore")

    def test_timestamp_order(self):
        row = self.rows[0]["arrival_ns"]
        row[1] = row[0]
        self.reject("receiver timestamps")

    def test_missing_terminal_ack(self):
        row = self.rows[1]
        row["delivery"] = row["delivery"].rsplit(" ", 1)[0] + " 0"
        self.reject("pipelined transfers")

    def test_auxiliary_signature(self):
        row = self.rows[1]
        fields = row["aux"].split()
        fields[5] = str(int(fields[5]) ^ 1)
        row["aux"] = " ".join(fields)
        self.reject("proposal stream")

    def test_peers(self):
        # Synthetic counters for a single decode layer batch plus one prefill batch.
        row = dict(hz=1_000, gqa="GQASTATS 0 2 1 2 36 36 100 100")
        r = dict(inputs=16, reuse=0, w1=1, w2=0, w3=0, w4=0, board_first=.5, board=.5, times=[.25])
        self.assertEqual(rivals.verify_gqa(row, r, "K"), (0, 2, 1))
        with self.assertRaisesRegex(ValueError, "physical worker"):
            rivals.verify_gqa(row, r, "N")
        with self.assertRaisesRegex(ValueError, "coverage"):
            rivals.verify_gqa(row, dict(r, inputs=17), "K")
        with self.assertRaisesRegex(ValueError, "clock"):
            rivals.verify_gqa(row, dict(r, times=[.49]), "K")


if __name__ == "__main__":
    unittest.main()

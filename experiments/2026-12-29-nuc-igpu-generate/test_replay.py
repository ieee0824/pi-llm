"""Mutation tests for offline paired results. No hardware required."""
from copy import deepcopy
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from four_report import read
from four_run import orders, prompts
from transcript import verify_transcript


class Audit(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.coding = verify_transcript(HERE / "runs" / "coding24")

    def test_valid_and_held_prompts(self):
        rows = read(HERE / "runs/coding24/observations.jsonl", "coding")
        self.assertEqual(len(rows), 32)
        self.assertEqual(sum(d["calls"] for d in rows), 34)
        self.assertEqual(sum(d["w4"] for d in rows), 68)
        groups = [set(text for _,text,_ in prompts(s)[0]) for s in ("coding","history","held")]
        self.assertEqual(list(map(len,groups)), [8,12,8])
        self.assertEqual(len(set.union(*groups)), 28)

    def test_warm_is_a_separate_repetition(self):
        self.assertEqual(prompts("warm"), prompts("held"))
        self.assertEqual(orders("held", False), ("AB", "BA", "BA", "AB"))
        self.assertEqual(orders("warm", False), ("AB", "BA")+orders("held", False))

    def test_reject_corrupt_transcript(self):
        with TemporaryDirectory() as tmp:
            root = Path(tmp) / "coding24"
            root.mkdir()
            src = HERE / "runs/coding24"
            (root / "observations.jsonl").write_bytes((src / "observations.jsonl").read_bytes())
            meta = json.loads((src / "control.json").read_bytes())
            meta["wire_sha256"] = "0"*64
            (root / "control.json").write_text(json.dumps(meta))
            with self.assertRaisesRegex(ValueError, "transcript hash"):
                verify_transcript(root)

    def reject(self, change):
        data = deepcopy(self.coding)
        change(data)
        with TemporaryDirectory() as tmp:
            path = Path(tmp) / "observations.jsonl"
            path.write_text("".join(json.dumps(d)+"\n" for d in data))
            with self.assertRaises(ValueError):
                read(path, "coding")

    def test_counter_corruption(self):
        for old, new in (("w4=1", "w4=0"), ("serial=74", "serial=75"),
                         ("calls=1", "calls=0"), ("groups=640", "groups=768"),
                         ("checked=0", "checked=607744"), ("error=none", "error=four-mismatch")):
            def corrupt(ds):
                s = ds[9]["replies"][-1]
                self.assertIn(old,s)
                ds[9]["replies"][-1] = s.replace(old,new)
            self.reject(corrupt)

    def test_prediction_and_state(self):
        def score(ds):
            row = ds[8]["wire"][1].split()
            row[3] = f"{int(row[3], 16)^1:08x}"
            ds[8]["wire"][1] = " ".join(row)
        def state(ds):
            row = ds[3]["replies"][1].split()
            row[3] = "0"
            ds[3]["replies"][1] = " ".join(row)
        self.reject(score)
        self.reject(state)
        self.reject(lambda ds: ds[8].update(prefix="PREFIX 2"))
        self.reject(lambda ds: ds[0].update(decode_ns=1))
        self.reject(lambda ds: ds[3].update(hz=3000000000))
        self.reject(lambda ds: ds.pop())
        self.reject(lambda ds: ds.reverse())


if __name__ == "__main__":
    unittest.main()

"""Protocol and timing tests for context.py. No model files or network required."""
import copy
from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import context
from analyze import Replay
from channel import STATE, LEGACY, valid_question
from paired import SNAP


class LimitTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.known = context.prior()
        cls.prompts = context.inputs(cls.known)

    def test_only_one_position_outside_the_context(self):
        ids, limit = self.prompts["ctx2048"]
        valid_question(ids, limit)
        self.assertEqual(len(ids)+limit-1, LEGACY[0])
        self.assertGreater(len(ids)+2-1, LEGACY[0])
        self.assertEqual(len(ids), 2048)
        cmd = context.overflow(ids)
        self.assertEqual(cmd.split()[:4], ["Q4", "ASK", "2", "0"])
        self.assertEqual(list(map(int, cmd.split()[4:])), ids)
        self.assertLess(len(cmd), 32768)
        with self.assertRaises(ValueError):
            context.overflow(ids[:-1])

    def test_boundary_then_reset_in_each_arm(self):
        for arm in ("A", "B"):
            order = [key for a, key in context.SEQUENCE if a == arm]
            self.assertEqual(order[order.index("ctx2048")+1], "twice")
            self.assertCountEqual(order, self.prompts)
        self.assertEqual(self.prompts["ctx256"][0], self.known["long"]["input"])
        bad = copy.deepcopy(self.known)
        bad["earlier"] = dict(input=self.prompts["ctx2048"][0])
        with self.assertRaisesRegex(ValueError, "not a new"):
            context.inputs(bad)

    def test_error_frame_and_retained_snapshot(self):
        ids, _ = self.prompts["ctx2048"]
        status = "Q4 STATUS 1 1 491 491 32897838496 32897838496 1 0"
        snapshot = ["> Q4 PREFIX", f"Q4 PREFIX 1 1 0 {SNAP}"]
        lines = [*snapshot, "> " + context.overflow(ids), "ERROR Q4 question",
                 "> VSTATE", STATE, "> Q4 STATUS", status, *snapshot, "> DETACH", "DETACHED"]
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "wire.log"
            path.write_text("\n".join(lines))
            q = Replay(path)
            context.check_overflow(q, ids)
            q.end()
            for idx, bad in ((3, "ERROR frame"), (5, "VSTATE 0"),
                             (7, status[:-1]+"1"), (9, "Q4 PREFIX 1 0 0 0")):
                path.write_text("\n".join(lines[:idx] + [bad] + lines[idx+1:]))
                with self.assertRaises(ValueError):
                    context.check_overflow(Replay(path), ids)

    def test_only_confirmed_settings_are_eligible_on_the_device(self):
        settings = dict(mode="pfast", prefill="off", reuse=True)
        context.selected(settings, "pfast", "off")
        for mode, method in (("sfast", "off"), ("pfast", "pair2")):
            with self.assertRaisesRegex(ValueError, "prior verified"):
                context.selected(settings, mode, method)
        with self.assertRaisesRegex(ValueError, "prior verified"):
            context.selected(dict(settings, reuse=False), "pfast", "off")

    def test_only_computed_positions_in_timing(self):
        row = dict(self.known["twice"], arm="B", skipped=16)
        a = context.timing(row)
        n = len(row["input"]) + len(row["tokens"]) - 17
        self.assertEqual(a["positions"], n)
        self.assertAlmostEqual(sum(a["ms"].values()) * n,
                               row["stats"]["total"] * 1000 / row["hz"])
        self.assertEqual(context.timing(dict(row, skipped=0))["positions"], n+16)


if __name__ == "__main__":
    unittest.main()

"""Offline checks for the post-Q8 time budget."""
import json
from pathlib import Path
import sys
import unittest
from xml.etree import ElementTree

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import analyze as a


class Profile(unittest.TestCase):
    def setUp(self):
        self.source = json.loads((a.DATA / "samples.json").read_text())
        self.seed, self.follow, self.repeat = a.base.arm(self.source["runs"], "jp", 2, a.OPT)

    def test_replay_and_totals(self):
        doc = a.analyze(self.source)
        self.assertEqual(doc, json.loads((HERE/"summary.json").read_text()))
        for name, stats in doc["decode"].items():
            parts = (*a.COMPONENTS, "score", "selection", "other", "outside")
            self.assertAlmostEqual(sum(stats[k]["mean"] for k in parts), stats["interval"]["mean"])
            self.assertAlmostEqual(sum(stats[k]["mean"] for k in a.base.GROUPS), stats["q8"]["mean"])
            projection = doc["projections"][name]
            self.assertEqual(projection["all"]["logical_bytes"], 2_235_187_200)
            self.assertAlmostEqual(sum(projection[k]["pct_q8"] for k in a.base.GROUPS), 100.)
        self.assertAlmostEqual(doc["decode"]["long"]["interval"]["mean"]-doc["required_ms_to_10"], 100)

    def test_first_phase(self):
        seed, rest = a.profile(self.seed)
        self.assertIsNone(rest)
        self.assertEqual(seed["new_positions"], 4066)
        for row, new in ((self.follow, 134), (self.repeat, 22)):
            first, rest = a.profile(row)
            self.assertEqual(first["new_positions"], new)
            self.assertAlmostEqual(first["first_s"], first["model_s"]+first["outside_s"])
            self.assertAlmostEqual(rest["interval"], 1000/row["tps"])

    def test_changed_route(self):
        self.repeat["identity"]["predictions"] = "0"*64
        with self.assertRaisesRegex(ValueError, "identity"):
            a.analyze(self.source)

    def test_bad_q8_partition(self):
        self.follow["opt"][2] += 1
        with self.assertRaisesRegex(ValueError, "Q8 partition"):
            a.profile(self.follow)

    def test_overlap(self):
        self.follow["qsa"][2] = self.follow["phase"][3]
        with self.assertRaisesRegex(ValueError, "overlap"):
            a.profile(self.follow)

    def test_bad_clock(self):
        self.follow["tps"] *= 2
        with self.assertRaisesRegex(ValueError, "receiver clock"):
            a.profile(self.follow)

    def test_no_empty_stream_statistics(self):
        self.follow["identity"]["eog"] = True
        with self.assertRaisesRegex(ValueError, "complete"):
            a.profile(self.follow)

    def test_chart(self):
        chart = ElementTree.parse(HERE / "profile.svg")
        labels = "".join(chart.getroot().itertext())
        doc = json.loads((HERE/"summary.json").read_text())
        for group in doc["decode"].values():
            self.assertIn(f'{group["interval"]["mean"]:.2f} ms', labels)
        for name in ("seed", "follow", "repeat"):
            self.assertIn(f'{doc["first"][name]["first_s"]["mean"]:.2f} 秒', labels)


if __name__ == "__main__":
    unittest.main()

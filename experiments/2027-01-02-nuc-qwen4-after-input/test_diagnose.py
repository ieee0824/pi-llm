"""Offline regression checks for accounting, scope and matching. No guest access."""
import copy
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import diagnose as d


class TestDiagnosis(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.raw = d.read(d.HERE / "board.json")
        cls.prior = d.read(d.HERE / "pr66.json")
        cls.result = d.report(d.HERE)

    def test_additive_budget(self):
        for case, doc in self.raw.items():
            if case in ("display", "chunks", "link"):
                continue
            for r in doc["rows"]:
                for phase in d.validate_current(r):
                    if phase:
                        summed = sum(phase[k] for k in d.PARTS)
                        self.assertAlmostEqual(summed+phase["outside"],phase["wall"])
                        self.assertLessEqual(phase["within_q8_prep"],phase["q8"])
                if r["predictions"] > 1:
                    post = d.profile(r)[1]
                    self.assertAlmostEqual(sum(post[k] for k in d.FAMILIES),post["q8"])

    def test_model_time_includes_first_projection(self):
        r = self.prior["board"]["sensors"][0]
        first, post = d.profile(r)
        self.assertAlmostEqual((first["q8"]+15*post["q8"])*r["hz"]/1000, r["ticks"][1], places=3)
        self.assertAlmostEqual((first["score_select"]+15*post["score_select"])*r["hz"]/1000,
                               sum(r["qsa"][2:]), places=4)

    def test_reject_counter_overlap(self):
        r = copy.deepcopy(self.raw["inventory"]["rows"][9])
        r["qsa"][3] += r["phase"][3]
        with self.assertRaisesRegex(ValueError, "overlap"):
            d.profile(r)

    def test_reject_wrong_tile_count(self):
        r = copy.deepcopy(self.raw["calendar"]["rows"][9])
        r["opt"][6] += 10
        with self.assertRaisesRegex(ValueError, "PV tiles"):
            d.profile(r)

    def test_reject_nonmatching_score_digest(self):
        doc = copy.deepcopy(self.raw["boundary"])
        doc["rows"][3]["top2_hash"] = "wrong"
        with self.assertRaisesRegex(ValueError, "identity"):
            d.boundary(doc)

    def test_reject_lost_trial(self):
        doc = copy.deepcopy(self.raw["inventory"])
        del doc["rows"][2]
        with self.assertRaisesRegex(ValueError, "design"):
            d.tail(doc)

    def test_reject_different_draft_result(self):
        doc = copy.deepcopy(self.raw["draft-inventory"])
        doc["rows"][2]["top2_hash"] = "wrong"
        with self.assertRaisesRegex(ValueError, "replay"):
            d.paired(doc,self.raw["inventory"])

    def test_client_clock(self):
        r = self.prior["clients"]["agent_first"][0]
        observed = d.client_row(r)
        self.assertAlmostEqual(observed["launch_to_symbol"], observed["launch_to_http"]
                               + observed["http_to_ask"] + observed["ask_to_done"]
                               + observed["done_to_symbol"])

    def test_history_and_threshold(self):
        self.assertGreater(self.result["boundary"]["min_ratio"], 5)
        for case in self.result["tasks"].values():
            for p, group in case["groups"].items():
                self.assertEqual(group["first"]["new"][0], 129)
                self.assertEqual(group["first"]["reused"][0], p)
                self.assertEqual("live_pct" in group["post"], p > 512)
                self.assertGreater(group["sensitivity"]["hypothetical_tps"]["q8"],
                                   group["post"]["predictions_s"][0])


if __name__ == "__main__":
    unittest.main()

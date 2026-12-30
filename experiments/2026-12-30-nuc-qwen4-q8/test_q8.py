"""Local schedule, counter, pairing, acceptance and input-integrity checks."""
import copy
import json
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import unittest

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from q8study import (BASE, KERNELS, METHODS, QUESTIONS, HELD, configs_for, inputs_for, phase,
                     previous, trials_for, verify_summary)
from score import compare, decide, develop, group, phase_cost
from micro import accounting
from bench import validate_stats


def sample(value=100, rate=10, first=2.0, tail=16):
    return dict(all_q8_ms=value, tail_q8_ms=value, tps=rate, first_s=first,
                predictions_per_s=rate * 1.1, all_model_ms=2*value, total_s=first + 1,
                all_prep_ms=1, tail=tail)


def trials(v=100, **kw):
    return [sample(v, **kw) for _ in range(4)]


class StudyTests(unittest.TestCase):
    def test_summary_json_keeps_selections_and_rejects_modified_metrics(self):
        with TemporaryDirectory() as d:
            folder = Path(d)
            for field in ("selected", "candidate"):
                path = folder / field
                path.mkdir()
                expected = {field: ("tvfast", "pair4"), "stats": {"ms": 59.03}}
                verify_summary(path, expected, True)
                verify_summary(path, expected, False)
                with self.assertRaises(FileExistsError):
                    verify_summary(path, expected, True)
                with self.assertRaisesRegex(ValueError, "summary mismatch"):
                    verify_summary(path, {**expected, "stats": {"ms": 59.04}}, False)
                with self.assertRaisesRegex(ValueError, "summary mismatch"):
                    verify_summary(path, {**expected, field: ("pfast", "pair4")}, False)

    def test_shapes_and_guards(self):
        self.assertEqual(accounting(False, True), (1632, 9, 27, 20, 116))
        self.assertEqual(accounting(True, False), (149504, 48, 4672, 752, 0))
        self.assertEqual(accounting(True, True)[-1], 40)

    def test_four_rotated_rounds_start_with_separate_audits(self):
        configs = configs_for("kernel", {})
        schedule = list(trials_for("kernel", configs, ()))
        self.assertEqual([r.config[0] for r in schedule[:6]], list(KERNELS))
        self.assertEqual(len(schedule), 30)
        self.assertTrue(all(r.spec[3] == (i < 6) for i, r in enumerate(schedule)))
        for turn in range(1, 5):
            self.assertEqual(len({r.config for r in schedule if r.turn == turn}), 6)
        self.assertEqual(schedule[18].config, configs[3])
        self.assertEqual(schedule[29].config, configs[3])

    def test_confirm_uses_a_matching_checkpoint_without_duplicate_trials(self):
        for configs in ([BASE] * 3, [BASE, BASE, ("pfast", "proj4")],
                        [BASE, ("vfast", "pair4"), ("vfast", "qkv4")]):
            checkpoint, seen = None, set()
            for t in trials_for("confirm", configs, QUESTIONS["confirm"]):
                if t.cache == "cold":
                    self.assertEqual(t.case, "prime")
                    checkpoint = t.config
                    continue
                self.assertEqual(checkpoint, t.config)
                self.assertNotIn(t, seen)
                seen.add(t)
            self.assertEqual(len(seen), len(set(configs)) * 2 * 5)

    def test_phase_boundaries_and_real_counts(self):
        r = dict(input=[3] * 40, skipped=16, tokens=[1] * 17,
                 stats=dict(total=800, ticks=[0, 400], jobs=29), calls=91,
                 first_s=2.11, total_s=4., display_tps=8., tps=7.7, predictions_per_s=8.3,
                 phase=[480, 240, 24, 800, 400, 40], hz=1000,
                 mode="pfast", method="pair4", case="x", iteration=1, audit=False)
        old = copy.deepcopy(r)
        costs = phase_cost(r)
        self.assertEqual(costs["actual"], 40)
        self.assertEqual(costs["tail"], 16)
        self.assertEqual(costs["tail_q8_ms"], 10)
        self.assertEqual(costs["all_q8_ex_prep_ms"], 9)
        with self.assertRaises(ValueError):
            group([r])
        with self.assertRaises(ValueError):
            phase(type("Q", (), {"ask": lambda self, cmd: "Q4 PHASE 480 241 24 800 400 40"})(),
                  r, True)
        for pos, value in enumerate([100, 411, 41, 802, 398, 24]):
            r = copy.deepcopy(old)
            r["phase"][pos] = value
            with self.assertRaises(ValueError):
                phase_cost(r)
        r = dict(old, tokens=[1], phase=[800, 400, 40]*2)
        self.assertIsNone(phase_cost(r)["tail_q8_ms"])
        r["phase"][2] -= 1
        with self.assertRaises(ValueError):
            phase_cost(r)

    def test_all_new_variants_require_grouped_experts(self):
        anchor = previous()["twice"]
        for name in KERNELS:
            r = copy.deepcopy(anchor)
            r["mode"] = name
            validate_stats(r)
            r["stats"]["ticks"][4] = 0
            with self.assertRaises(ValueError):
                validate_stats(r)

    def test_development_requires_wins_and_prefers_simple_within_band(self):
        configs = configs_for("kernel", {})
        controls = {c: trials() for c in configs}
        self.assertEqual(develop(controls, configs, "all_q8_ms", 1)[0], configs[0])
        controls[configs[1]] = trials(98.4)
        controls[configs[4]] = trials(98.0)
        self.assertEqual(develop(controls, configs, "all_q8_ms", 1)[0], configs[1])
        controls[configs[1]] = trials(98.4, rate=9.8)
        self.assertEqual(develop(controls, configs, "all_q8_ms", 1)[0], configs[4])
        a, b = trials(), [sample(v) for v in (92, 91, 105, 102)]
        self.assertFalse(compare(a, b, "all_q8_ms", 1)["passed"])
        self.assertFalse(compare(a, trials(94, tail=1), "tail_q8_ms", 1)["passed"])

    def test_first_requires_q8_savings_too(self):
        configs = [("pfast", m) for m in METHODS]
        by_mode = dict(zip(configs, [trials(), trials(101, first=1.8), trials(96, first=1.92)]))
        result = decide("input", {"twice": by_mode}, configs)
        self.assertEqual(result["selected"], configs[2])

    def test_failed_kernel_never_leaks_into_final_choice(self):
        a, b, c = BASE, ("vfast", "pair4"), ("vfast", "proj4")
        rows = dict(jp={a: trials(), b: trials(98), c: trials(95, first=1.75)},
                    en={a: trials(), b: trials(100), c: trials(95, first=1.75)})
        result = decide("confirm", rows, [a, b, c])
        self.assertEqual(result["selected"], a)
        self.assertTrue(result["recheck"])
        rows["en"][b] = trials(97)
        result = decide("confirm", rows, [a, b, c])
        self.assertEqual(result["selected"], c)
        self.assertFalse(result["recheck"])

    def test_holdout_fingerprints_and_preexisting_id_sequences(self):
        known = previous()
        self.assertEqual(len({v[1] for v in HELD.values()}), 4)
        for key in HELD:
            fake = [dict(case=key, input=known["twice"]["input"])]
            with self.assertRaises(ValueError):
                inputs_for(known, [key], HELD, fake)
            fake[0]["input"] = fake[0]["input"] + [4]
            with self.assertRaises(ValueError):
                inputs_for(known, [key], HELD, fake)


if __name__ == "__main__":
    unittest.main()

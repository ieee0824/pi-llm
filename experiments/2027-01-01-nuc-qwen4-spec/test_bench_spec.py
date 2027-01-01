"""No device, model, subprocess or network access is needed for these tests."""
import argparse
from contextlib import nullcontext
import hashlib
import json
from pathlib import Path
from types import SimpleNamespace
import sys
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import MagicMock, patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import bench_spec as spec


def measurement(mode, counts, predictions=8):
    row = dict(predictions=predictions, spec=counts, mode=mode, visible=predictions, tps=10.,
               first_s=.1, total_s=.8, wall_s=.9, hz=1000, decode=[0, 70])
    row.update(spec.metrics(row))
    return row


class Counters(unittest.TestCase):
    def test_rejected_positions_still_cost_work(self):
        row = measurement(2, [1, 2, 7, 2])
        self.assertEqual(row["singles"], 2)
        self.assertEqual(row["evaluated"], 12)
        self.assertEqual(row["discarded"], 5)
        self.assertEqual(row["acceptance"], 2/7)
        self.assertEqual(row["q8_ms_per_committed"], 10)
        self.assertAlmostEqual(row["q8_ms_per_evaluated"], 70/12)

    def test_short_and_full_match(self):
        self.assertIsNone(measurement(0, [0]*4, 1)["q8_ms_per_committed"])
        row = measurement(5, [1, 1, 4, 4])
        self.assertEqual(row["singles"], 1)
        self.assertEqual(row["evaluated"], 7)
        self.assertEqual(row["discarded"], 0)
        self.assertEqual(row["acceptance"], 1)
        self.assertEqual(measurement(4, [6, 0, 6, 0])["singles"], 1)

    def test_reject_impossible_or_silently_disabled_counters(self):
        for mode, counts in [(0, [1, 0, 1, 0]), (1, [0, 1, 3, 1]), (2, [1, 1, 3, 1]),
                             (3, [1, 1, 4, 5]), (3, [6, 0, 6, 3]), (4, [0]*4),
                             (5, [6, 0, 6, 0]), (5, [0, 1, 3, 0])]:
            with self.subTest(mode=mode, counts=counts), self.assertRaises(ValueError):
                measurement(mode, counts)

    def test_audit_first_and_balanced_order(self):
        modes = spec.parse_modes("3,0,1,3")
        plan = list(spec.schedule(modes, 2))
        self.assertEqual(plan[:3], [(0, 0), (0, 3), (0, 1)])
        self.assertEqual(plan[3:7], [(1, mode) for mode in modes])
        self.assertEqual(plan[7:], [(2, mode) for mode in modes[::-1]])
        self.assertEqual(list(spec.schedule(modes, 2, audit_only=True)), plan[:3])
        self.assertEqual(list(spec.schedule(modes, 2, timed_only=True)), plan[3:])
        for bad in ["", "6", "01", "0,1 ", "-1", "1,"]:
            with self.assertRaises(argparse.ArgumentTypeError):
                spec.parse_modes(bad)

    def test_ignore_audit_for_speed(self):
        audited = dict(measurement(0, [0]*4), round=0, tps=100.)
        normal = dict(measurement(0, [0]*4), round=1)
        summary = spec.summary([audited, normal, dict(normal, round=2, tps=8.)])
        self.assertEqual(summary["0"]["count"], 2)
        self.assertEqual(summary["0"]["tps"], dict(median=9., min=8., max=10.))
        self.assertIsNone(summary["0"]["acceptance"])


class Replay(unittest.TestCase):
    def setUp(self):
        folder = TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.out = Path(folder.name)
        self.ids = [1]*64
        self.steps = []
        self.q = MagicMock()
        self.q.hello.return_value = (spec.COUNT, spec.STATE, 1)
        self.q.memory.return_value = {"free_bytes": 1000}
        self.q.limits.return_value = (32768, 1024)
        self.q.session_last.return_value = {"skipped": 48}
        self.args = SimpleNamespace(case="smoke", tokens=8, out=self.out, rounds=1,
                                    trial=1, resume=None, modes=[0, 2], audit_only=False,
                                    timed_only=False, keep_session=False, also_audit=None)
        self.change = None
        for p in (patch.object(spec, "fixture", return_value=self.ids),
                  patch.object(spec, "collect"), patch.object(spec, "counters", return_value=[0]*4),
                  patch.object(spec.qsa, "configure"), patch.object(spec.qsa, "restore"),
                  patch.object(spec.board, "set_mode"), patch.object(spec.board.terminal, "header_state"),
                  patch.object(spec.board, "measure", side_effect=self.measure),
                  patch.object(spec.board, "client", return_value=nullcontext(self.q)),
                  patch("builtins.print")):
            p.start()
            self.addCleanup(p.stop)

    def measure(self, q, out, case, task, step, scope, previous, fixed_skip, free):
        self.steps.append((task.audit, previous is not None))
        _, cap = spec.board.step_input(case, step)
        row = measurement(0, [0]*4, cap)
        identity = dict(input_hash=spec.digest(self.ids), limit=cap, predictions=f"t{cap}", eog=False,
                        revision=spec.REVISION, plan=spec.PLAN, method=spec.METHOD)
        if task.audit:
            (out / "smoke-direct.ref.f32").write_bytes(b"scores")
            identity.update(first=hashlib.sha256(b"scores").hexdigest(), logits="L", routes="R")
            spec.save(out / "smoke-direct.ref.json", identity)
        if self.change and task.name.endswith("spec2") and (
                task.audit == (self.change != "predictions")):
            identity[self.change] = "different"
        return dict(row, identity=identity, session={"skipped": 48 if previous else 0})

    def test_cold_once_and_warm_timing(self):
        self.args.keep_session = True
        spec.run(self.args)
        doc = json.loads((self.out / "smoke-t1/run.json").read_text())
        self.assertEqual(self.steps, [(True, False), (True, True), (False, True), (False, True)])
        self.assertEqual(doc["audited"], [0, 2])
        self.assertNotIn((self.out / "smoke-t1/.scope").read_text(), json.dumps(doc))
        self.args.trial, self.args.resume, self.args.keep_session = 2, 1, False
        self.args.timed_only = True
        spec.run(self.args)
        self.assertEqual(self.steps[4:], [(False, True), (False, True)])
        spec.qsa.restore.assert_called_once_with(self.q, 7)

    def test_no_unaudited_timed_mode(self):
        self.args.keep_session = True
        spec.run(self.args)
        self.args.trial, self.args.resume, self.args.timed_only = 2, 1, True
        self.args.modes = [3]
        with self.assertRaisesRegex(ValueError, "unaudited"):
            spec.run(self.args)
        self.assertEqual(spec.board.client.call_count, 1)

    def test_extra_audit_then_resume_longer_with_no_new_cold_prefix(self):
        self.args.keep_session = True
        self.args.also_audit = 400
        spec.run(self.args)
        first = json.loads((self.out / "smoke-t1/run.json").read_text())
        self.assertEqual(first["control"]["predictions"], "t8")
        self.assertEqual(first["also_audit"]["control"]["predictions"], "t400")
        self.assertEqual(len(first["also_audit"]["rows"]), 2)
        self.assertEqual(first["summary"]["0"]["count"], 1)
        self.args.trial, self.args.resume, self.args.keep_session = 2, 1, False
        self.args.also_audit, self.args.tokens, self.args.timed_only = None, 400, True
        spec.run(self.args)
        second = json.loads((self.out / "smoke-t2/run.json").read_text())
        self.assertEqual(second["control"], first["also_audit"]["control"])
        self.assertEqual(len(second["rows"]), 2)
        self.assertEqual(self.steps, [(True, False)] + [(True, True)]*3 + [(False, True)]*4)
        self.q.clear_session.assert_not_called()

    def test_no_timed_limit_without_control(self):
        self.args.keep_session = True
        spec.run(self.args)
        self.args.trial, self.args.resume, self.args.timed_only, self.args.tokens = 2, 1, True, 400
        with self.assertRaisesRegex(ValueError, "unaudited timed limit"):
            spec.run(self.args)
        self.assertEqual(spec.board.client.call_count, 1)

    def test_cannot_resume_plain_as_audited(self):
        self.args.keep_session = True
        spec.run(self.args)
        self.args.trial, self.args.resume, self.args.audit_only = 2, 1, True
        spec.run(self.args)
        self.assertEqual(self.steps[4:], [(True, False), (True, True)])
        self.q.clear_session.assert_called_once()

    def test_divergence_is_fatal_and_cleanup_still_runs(self):
        for trial, change in enumerate(("first", "logits", "routes", "predictions"), 1):
            self.args.trial, self.change = trial, change
            with self.subTest(field=change), self.assertRaisesRegex(ValueError, "different"):
                spec.run(self.args)
            self.assertFalse((self.out / f"smoke-t{trial}/run.json").exists())
        self.assertEqual(spec.qsa.restore.call_count, 4)


if __name__ == "__main__":
    unittest.main()

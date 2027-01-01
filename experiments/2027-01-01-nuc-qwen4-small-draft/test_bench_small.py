"""Replay short draft trials without model files, a network, or any subprocess."""
import argparse
from contextlib import nullcontext
import json
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
from types import SimpleNamespace
import unittest
from unittest.mock import MagicMock, patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import bench_small as bench


class Trials(unittest.TestCase):
    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.args = SimpleNamespace(case="smoke", out=Path(tmp.name), tokens=8, rounds=2,
                                    modes=bench.modes("off,pair"), trial=1, cold=False,
                                    audit_only=False, helper="helper", model="model")
        self.q = MagicMock()
        self.q.hello.return_value = (bench.COUNT, bench.STATE, 1)
        self.q.memory.return_value = {"free_bytes": 1000}
        self.q.limits.return_value = (32768, 1024)
        self.q.decode.side_effect = self.decode
        self.drafts, self.steps = [], []
        self.drift = None
        self.ids = [11]*64
        self.control = {}
        for p in (patch.dict(sys.modules, small=SimpleNamespace(SmallDraft=self.new)),
                  patch.object(bench, "fixture", return_value=self.ids),
                  patch.object(bench, "published", return_value=self.control),
                  patch.object(bench, "collect"),
                  patch.object(bench, "counters", side_effect=lambda *a: self.counts),
                  patch.object(bench.board, "client", return_value=nullcontext(self.q)),
                  patch.object(bench.board, "measure", side_effect=self.measure),
                  patch.object(bench.board, "set_mode"),
                  patch.object(bench.qsa, "configure"), patch.object(bench.qsa, "restore"),
                  patch.object(bench.time, "monotonic", return_value=100.),
                  patch("builtins.print")):
            p.start()
            self.addCleanup(p.stop)

    def new(self, helper, model, policy):
        self.assertEqual((helper, model, policy), ("helper", "model", "pair"))
        context = MagicMock()
        context.__enter__.return_value.stats.return_value = {"proposed": 2, "triples": 0}
        self.drafts.append(context)
        return context

    def decode(self, ids, limit, audit, *, drafter, session):
        self.assertEqual((ids, limit), (self.ids, 8))
        if drafter is not None:
            self.assertIs(drafter, self.drafts[-1].__enter__.return_value)
        self.counts = [0]*4 if drafter is None else [2, 0, 2, 1]
        ident = dict(input_hash=bench.digest(ids), limit=limit, predictions="tokens", eog=False)
        if audit:
            ident.update(first="first", logits="logits", routes="routes")
        if drafter is not None and self.drift == audit:
            ident["routes" if audit else "predictions"] = "mismatch"
        return dict(ask_s=100.5, identity=ident), b""

    def measure(self, q, out, case, task, step, scope, previous, fixed_skip, free):
        self.steps.append((task.audit, previous is not None))
        ids, limit = bench.board.step_input(case, step)
        result, _ = q.decode(ids, limit, task.audit, session=(scope, 48, 2))
        return dict(identity=result["identity"], predictions=8, visible=8, tps=20.,
                    first_s=.25, total_s=.6, wall_s=1.25, hz=1000, decode=[0, 70])

    def read(self):
        return json.loads((self.args.out / "smoke-t1/run.json").read_text())

    def test_cold_first_then_warm_with_fresh_helpers(self):
        bench.run(self.args)
        doc = self.read()
        self.assertEqual(self.steps, [(True, False), (True, True)] + [(False, True)]*4)
        self.assertEqual([r["policy"] for r in doc["rows"]], ["off", "pair", "off", "pair", "pair", "off"])
        self.assertEqual(len(self.drafts), 3)
        for context in self.drafts:
            context.__exit__.assert_called_once()
        self.assertEqual(doc["rows"][1]["draft"], {"proposed": 2, "triples": 0})
        self.assertEqual(doc["rows"][0]["draft"], {})
        self.assertEqual(doc["summary"]["pair"]["evaluated"]["median"], 8)
        self.assertEqual(doc["summary"]["pair"]["wall_first_s"]["median"], .75)
        self.assertEqual(doc["summary"]["pair"]["wall_tps"]["median"], 8/1.25)
        self.q.ask.assert_any_call("Q4 DRAFT", "Q4 DRAFT 1 3")
        self.q.ask.assert_any_call("Q4 SPEC", "Q4 SPEC 0")
        bench.qsa.restore.assert_called_once_with(self.q, 7)
        with self.assertRaises(FileExistsError):
            bench.run(self.args)

    def test_cold_all_timed(self):
        self.args.cold = True
        bench.run(self.args)
        self.assertEqual(self.steps[2:], [(False, False)]*4)
        self.assertEqual(self.q.clear_session.call_count, 4)

    def test_audits_do_not_contaminate_timing(self):
        self.args.audit_only = True
        bench.run(self.args)
        self.assertEqual(self.read()["summary"], {})
        self.assertEqual(len(self.steps), 2)

    def test_drift_fails_closed_and_restores(self):
        for i, audit in enumerate((True, False), 1):
            self.args.trial, self.drift = i, audit
            with self.subTest(audit=audit), self.assertRaisesRegex(ValueError, "different"):
                bench.run(self.args)
            self.assertFalse((self.args.out / f"smoke-t{i}/run.json").exists())
            self.drafts[-1].__exit__.assert_called_once()
        self.assertEqual(bench.qsa.restore.call_count, 2)

    def test_old_reference_mismatch_stops_before_draft(self):
        self.control["first"] = "other"
        with self.assertRaisesRegex(ValueError, "published"):
            bench.run(self.args)
        self.assertEqual(self.drafts, [])

    def test_require_scalar_control_and_distinct_modes(self):
        for text in ("off,off", "pair", "off,bad", "off,", ""):
            with self.subTest(text=text), self.assertRaises(argparse.ArgumentTypeError):
                bench.modes(text)


if __name__ == "__main__":
    unittest.main()

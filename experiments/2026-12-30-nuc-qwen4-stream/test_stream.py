"""Offline checks for the single-vector layout experiment."""
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import Mock, call, patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import stream_study as s
from stream_study import terminal as t, prepare as p, d


class TestStream(unittest.TestCase):
    def test_deferred_reference_can_resume_only_after_valid_board_replay(self):
        with TemporaryDirectory() as name, patch.object(s.q8, "DISK") as disk, \
                patch.object(s.q8, "compare_mac") as verify:
            disk.is_mount.return_value = False
            path = Path(name)
            args = dict(live=False, raw=True, binary=None)
            def check(**kwargs):
                value = dict(audited=2)
                s.check_external(path, "runs", [], value, **{**args, **kwargs})
                return value["reference"]
            with self.assertRaises(ValueError):
                check(defer=True, raw=False)
            self.assertEqual(check(defer=True), "deferred")
            self.assertEqual(check(), "deferred")
            self.assertTrue((path/"on-device/summary.json").is_file())
            self.assertFalse((path/"reference.json").exists())
            self.assertFalse((path/"summary.json").exists())
            verify.assert_not_called()
            with self.assertRaises(ValueError):
                check(defer=True)
            with self.assertRaises(ValueError):
                s.check_external(path, "runs", [], dict(audited=1), **args)
            def complete(rows, cases, folder, binary, raw):
                if binary:
                    (folder/"reference.json").write_text("{}")
            verify.side_effect = complete
            self.assertEqual(check(binary=Path("verifier")), "matched")
            self.assertEqual(check(), "matched")
            self.assertTrue((path/"summary.json").exists())
            with self.assertRaises(ValueError):
                check(binary=Path("verifier"))

    def test_failed_verification_is_never_deferred(self):
        with TemporaryDirectory() as name, patch.object(s.q8, "DISK") as disk:
            disk.is_mount.return_value = False
            path = Path(name)
            (path/"reference-failed.json").write_text("{}")
            with self.assertRaises(ValueError):
                s.check_external(path, "runs", [], {}, live=False, raw=True,
                                 binary=None, defer=True)
            self.assertFalse((path/"reference-deferred.json").exists())

    def test_whole_stage_and_boundaries(self):
        self.assertEqual(len(set(s.MODES)), 15)
        cfg = list(s.schedule("develop", None))
        trials = [r for r in cfg if r.cache == "hit"]
        self.assertEqual([r.config[0] for r in trials[:15]], list(s.MODES))
        self.assertEqual(len(trials), 75)
        self.assertEqual(len(cfg), 148)
        self.assertEqual(sum(r.turn != 0 for r in trials), 60)
        mode = "bc-du16-tvfast"
        self.assertEqual(len(list(s.schedule("edge", mode))), 6)
        long = list(s.schedule("long2032", mode))
        self.assertEqual(len(long), 4)
        self.assertTrue(all(r.turn == 0 for r in long))
        for stage in ("dedup", *s.CASES):
            main = [r for r in s.schedule(stage, mode) if r.case != "prime" and r.turn]
            self.assertEqual([r.config[0] for r in main],
                             [s.BASE, mode, mode, s.BASE, mode, s.BASE, s.BASE, mode])
        self.assertEqual(len(s.control(d.DEV)["tokens"]), 32)

    def test_projection_counts_and_fallback(self):
        r = dict(tokens=[0]*32, input=[0]*97, skipped=16, twos=0, fours=20, method="mix4")
        for mode in s.MODES:
            r["mode"] = mode
            a, b, c = t.layouts(mode)
            v = [30_720 if b else 0, 4480 if a else 0, 5984 if c else 0, 0]
            s.verify_counts(r, v)
            if c:
                s.verify_counts(r, [*v[:2], 5983, 1])
            for i in range(4):
                bad = v.copy()
                bad[i] += 1
                with self.assertRaises(ValueError):
                    s.verify_counts(r, bad)
        for x in [-1, 0.0, True]:
            with self.assertRaises(ValueError):
                s.verify_counts(r, [30720, 4480, 5984, x])

    def test_tie_prefers_smaller_allocations(self):
        def result(n, ok=True):
            return dict(improved=ok, values=dict(tps=dict(median=n)))
        results = {k: result(9, False) for k in s.MODES}
        self.assertEqual(s.select(results), s.BASE)
        results["bc-du16-tvfast"] = result(10)
        results["u16-tvfast"] = result(9.991)
        self.assertEqual(s.select(results), "u16-tvfast")
        results["u16-tvfast"] = result(9.989)
        self.assertEqual(s.select(results), "bc-du16-tvfast")

    def test_caps_and_explicit_views(self):
        caps = ["Q4 " + cap + " 1" for cap in
                ("Q8", "JOINT", "BLOCK4", "EXPERT", "MIXER", "DECODE", "STREAM")]
        for mode in s.MODES[2:]:
            q = Mock()
            r, e, z = t.layouts(mode)
            expected = caps + (["Q4 DENSE 1"] if z else [])
            q.ask.side_effect = [*expected[:-1], "ERROR Q4 command"]
            with self.assertRaises(ValueError):
                t.q8_selection(q, mode)
            self.assertNotIn(call("Q4 PACK"), q.ask.call_args_list)
            q.reset_mock()
            answers = [f"Q4 STREAM ROUTERS {p.R} 0"] if r else []
            if e:
                answers.append(f"Q4 STREAM EXPERTS {r} {p.E}")
            if z:
                answers.append(f"Q4 DENSE PACK {p.D}")
            q.ask.side_effect = ["Q4 SMP 2", "Q4 MODE x-tvfast 4 0", *expected,
                                 t.PACK_RECEIPT, *answers, f"Q4 MODE {mode} 4 0"]
            self.assertEqual(t.configure(q, q8=mode), (2, "mix4"))
            self.assertEqual(q.ask.call_args_list.count(call("Q4 STREAM EXPERTS")), int(bool(e)))
            self.assertEqual(q.ask.call_args_list.count(call("Q4 STREAM ROUTERS")), int(bool(r)))
            self.assertEqual(q.ask.call_args_list.count(call("Q4 DENSE PACK")), int(bool(z)))
            q.ask.side_effect = [f"Q4 MODE {mode} 4 0"]
            with self.assertRaises(ValueError):
                t.extra_panels(q, mode, False)
        q = Mock()
        self.assertEqual(t.extra_panels(q, s.BASE, True), 0)
        q.ask.assert_not_called()

    def test_already_resident_extra_views_and_bad_replies(self):
        q = Mock()
        q.ask.side_effect = [f"Q4 STREAM ROUTERS {p.R} {p.E}",
                             f"Q4 STREAM EXPERTS {p.R} {p.E}", f"Q4 DENSE PACK {p.D}"]
        self.assertEqual(t.extra_panels(q, "bc-wu16-tvfast", True), p.R+p.E+p.D)
        q.ask.side_effect = [f"Q4 STREAM INFO {p.R} {p.E}", f"Q4 DENSE INFO {p.D}"]
        self.assertEqual(t.extra_panels(q, "fc-u16-tvfast", False), p.R+p.D)
        for r, e in ((0, p.E), (p.R, 0), (p.R, p.E+16)):
            q.ask.side_effect = [f"Q4 STREAM INFO {r} {e}"]
            with self.assertRaises(ValueError):
                t.extra_panels(q, "wu16-tvfast", False)


if __name__ == "__main__":
    unittest.main()

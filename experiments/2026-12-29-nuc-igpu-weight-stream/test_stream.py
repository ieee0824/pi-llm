"""Protocol-only tests. Mock input is never written to hardware logs."""
import contextlib
import io
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import stream
import test_session
import readout
import rated
import mix
import stop

CACHE = ("IGPU CACHE glob=00000000,00000037,00000037 "
         "lncf=00100000,00000030,00100000 pat=00000003\n")


def fixture(start, mode):
    n = start + 1
    s = test_session.mock_connection(start, ["base"])
    s = s.replace(f"NEXT {n} base", f"NEXT {n} {mode}")
    idx = 2 if mode.startswith("cache") else 5 if mode.startswith("llc") else 0
    large = 92 if mode.endswith("huge") else 0
    detail = (f"IGPU STREAM name={mode} fd={int(mode.startswith('direct'))} index={idx} "
              f"eligible=92 large={large} small={stream.vocab.WEIGHTS//4096-large*512}\n")
    return (s.replace("IGPU PRIVATE chunks=", detail+"IGPU PRIVATE chunks=")
            .replace("IGPU FREQ ", CACHE+"IGPU RPS cap=00000000 info=00000000 "
                     "request=00000000 control=00000000\nIGPU FREQ "))


def candidate(start, mode):
    q = stream.plain(mode)
    s = fixture(start, q).replace(f"NEXT {start+1} {q}", f"NEXT {start+1} {mode}")
    s = s.replace("limit=336 ", f"limit={stream.History.limits[mode]} ")
    stock = mode in stream.MODES
    level = "stock" if stock else "mid" if mode == "mid" else "rated"
    goal = "ffffffff" if stock else "12000000" if mode == "mid" else "25800000"
    rate = (f"IGPU RATE name={level} guc=00000001 target={goal} applied={goal} "
            f"restored={'ffffffff' if stock else '06000000'}\n")
    return s.replace("cap=00000000 info=00000000 request=00000000",
                     "cap=00040019 info=00000e00 request=06000000").replace("IGPU RPS ",rate+"IGPU RPS ")


class Tests(unittest.TestCase):
    def test_rated_plan_and_report(self):
        for table, stock, modes in (
                (CACHE, list(stream.MODES), ["rated", "rateddirect"]),
                (CACHE.replace("00000037", "00000000"), ["base", "direct", "huge", "directhuge"],
                 ["rated", "rateddirect", "ratedhuge", "rateddirecthuge"])):
            h = stream.History()
            for i, mode in enumerate(stock+stock[::-1]):
                stream.session.replay(candidate(i, mode).replace(CACHE, table), h)
            todo = ["mid"]+modes+modes[::-1]+["base"]
            self.assertEqual(rated.remaining(h), todo)
            with self.assertRaises(ValueError):
                rated.show(h)
            for mode in todo:
                stream.session.replay(candidate(h.last, mode).replace(CACHE, table), h)
            with contextlib.redirect_stdout(io.StringIO()) as s:
                rated.show(h)
            self.assertIn("restores="+str(len(todo)-1), s.getvalue())
            self.assertEqual(s.getvalue().count("both_ge_3pct_at_same_clock="), 2*len(modes))
            if len(stock) <= 4:
                extra = rated.remaining(h, True)
                self.assertEqual(extra, ["ratedlow", "ratedone", "ratedtwo",
                                         "ratedtwo", "ratedone", "ratedlow"])
                for mode in extra:
                    stream.session.replay(candidate(h.last, mode).replace(CACHE, table), h)
                with contextlib.redirect_stdout(io.StringIO()):
                    rated.show(h, True)
                self.assertEqual(h.last, 24)
                self.assertEqual(set(mix.paired(h)[1]), set(stock+modes))
            else:
                with self.assertRaises(ValueError):
                    rated.remaining(h, True)
            h.runs[-1], h.runs[-2] = h.runs[-2], h.runs[-1]
            with self.assertRaises(ValueError):
                rated.show(h, len(stock) <= 4)

    def test_rated_presets(self):
        h = stream.session.replay(candidate(0, "base"), stream.History())
        self.assertEqual(set(h.available()), set(stream.MODES + stream.RATED))
        for i, mode in enumerate(stream.RATED, 1):
            stream.session.replay(candidate(i, mode), h)
        self.assertEqual(h.last, 1+len(stream.RATED))
        self.assertEqual(h.rates[-1]["restored"], "06000000")
        with self.assertRaises(ValueError):
            stream.session.replay(fixture(h.last, "base"), h)

    def test_changing_recommendation_and_wrong_thread_limit(self):
        h = stream.session.replay(candidate(0, "base"), stream.History())
        stream.session.replay(candidate(1, "mid").replace("info=00000e00", "info=19000700"), h)
        stream.session.replay(candidate(2, "rated").replace("info=00000e00", "info=19000800"), h)
        with self.assertRaises(ValueError):
            stream.session.replay(candidate(3, "ratedlow").replace("limit=64 ", "limit=336 "), h)

    def test_rated_requires_own_and_restored_value(self):
        for a, b in (("guc=00000001", "guc=00000000"), ("cap=00040019","cap=0004001a"),
                     ("name=rated ", "name=stock "), ("applied=25800000", "applied=12000000"),
                     ("restored=06000000", "restored=00000000"),
                     ("control=00000000", "control=00000001"),
                     ("target=25800000", "target=ffffffff")):
            h = stream.session.replay(candidate(0, "base"), stream.History())
            part = candidate(1, "rateddirecthuge")
            self.assertIn(a, part)
            with self.subTest(a=a), self.assertRaises(ValueError):
                stream.session.replay(part.replace(a, b), h)
        with self.assertRaises(ValueError):
            stream.session.replay(candidate(1, "rated"), stream.History())
        for guc in ("00000000", "00000002", "80000001", "ffffffff"):
            h = stream.session.replay(candidate(0, "base").replace("guc=00000001","guc="+guc),
                                      stream.History())
            self.assertEqual(h.available(), list(stream.MODES))

    def test_archived_refusal_and_widths(self):
        h = stream.session.read_logs([stream.HERE/f"board-15{x}.log" for x in "ab"], stream.History)
        text = (stream.HERE/"board-15c.log").read_bytes().decode("ascii")
        stop.verify(text, h)
        for damaged in (text.replace("submitted=0", "submitted=1"),
                        text.replace("target=ffffffff", "target=12000000"),
                        text.replace("after_render=00000000", "after_render=00000001"),
                        text.replace("session-rate-changed", "unexpected")):
            with self.assertRaises(ValueError):
                stop.verify(damaged, h)
        self.assertEqual(mix.mix("coding"), (229,259,11,17))
        self.assertEqual(mix.mix("history"), (52,176,17,25))
        with contextlib.redirect_stdout(io.StringIO()) as s:
            for name in ("coding", "history"):
                mix.summarize(h, name)
        self.assertEqual(s.getvalue().count("GPU_widths=none GPU_calls=0"), 2)

    def test_full_protocol(self):
        h = stream.History()
        for i, mode in enumerate(stream.MODES):
            stream.session.replay(fixture(i, mode), h)
        self.assertEqual(h.last, len(stream.MODES))
        with contextlib.redirect_stdout(io.StringIO()) as s:
            h.report()
        self.assertEqual(s.getvalue().count("CPU4_reference_ms"), 1)
        self.assertEqual(s.getvalue().count("GPU_over_CPU_time="), len(stream.MODES))

    def test_balanced_summary(self):
        h = stream.session.replay(fixture(0, "base"), stream.History())
        plan = list(stream.MODES) + list(reversed(stream.MODES))
        self.assertEqual(readout.check_prefix(h), plan[1:])
        with self.assertRaises(ValueError):
            readout.show(h)
        for i, name in enumerate(plan[1:], 1):
            stream.session.replay(fixture(i, name), h)
        with contextlib.redirect_stdout(io.StringIO()) as s:
            readout.show(h)
        self.assertIn("scores=126410752", s.getvalue())
        self.assertEqual(s.getvalue().count("both_ge_3pct_at_same_clock="), 16)
        h.runs[1], h.runs[2] = h.runs[2], h.runs[1]
        with self.assertRaises(ValueError):
            readout.show(h)

    def test_cannot_relabel_measurements(self):
        for mode, old, new in (
                ("direct", "fd=1", "fd=0"), ("direct", "name=direct", "name=base"),
                ("huge", "large=92", "large=91"), ("huge", "small=376", "small=377"),
                ("llc", "index=5", "index=2"), ("cache", "00000030", "00000010"),
                ("cache", "pat=00000003", "pat=ffffffff"),
                ("llc", "00000037,00000037", "00000037,00000000"),
                ("base", "eligible=92", "eligible=93"), ("base", CACHE, CACHE+CACHE),
                ("base", CACHE, ""), ("base", "request=00000000", "request=xyz"), ("base", "lncf=00100000", "lncf=00000000"),
                ("directhuge", "name=directhuge", "name=directhuge extra=0")):
            text = fixture(1, mode)
            self.assertIn(old, text)
            with self.subTest(change=old), self.assertRaises(ValueError):
                stream.session.replay(text.replace(old, new), stream.History())

    def test_reject_changed_placements_and_snapshots(self):
        for old, new in (("eligible=92", "eligible=90"), ("glob=00000000", "glob=00000004")):
            h = stream.session.replay(fixture(0, "base"), stream.History())
            with self.assertRaises(ValueError):
                stream.session.replay(fixture(1, "direct").replace(old, new), h)

    def test_no_promotion_or_unverified_selector(self):
        c = dict(glob="00000000,00000000,00000000", lncf="00100000,00000000,00000000",
                 pat="00000003")
        self.assertEqual(stream.supported(0, c), ["base", "direct"])
        self.assertEqual(stream.supported(1, c), ["base", "direct", "huge", "directhuge"])
        with self.assertRaises(ValueError):
            stream.programs(b"")
        with self.assertRaises(ValueError):
            stream.session.replay(test_session.mock_connection(0, ["base"]), stream.History())
        with self.assertRaises(ValueError):
            stream.session.replay(fixture(1, "direct"), stream.session.History())

    def test_cli_refuses_unsafe_combinations(self):
        for args in ([], ["--boot", "x", "--runs", "huge"], ["--attach", "x", "--runs", "llc"],
                     ["--check", "--finish"], ["--boot", "x", "--finish"],
                     ["--attach", "x", "--after", "prior", "--runs", "0x2"],
                     ["--boot", "x", "--efi", "x"], ["--attach", "x", "--timeout", "0"]):
            with self.subTest(args=args), contextlib.redirect_stderr(io.StringIO()), self.assertRaises(SystemExit):
                stream.parse(args)


if __name__ == "__main__":
    unittest.main()

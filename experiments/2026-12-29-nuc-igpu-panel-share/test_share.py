"""Synthetic transcript cases only. Never used as performance data."""
import contextlib
import io
from pathlib import Path
import sys
import unittest
sys.path.insert(0, str(Path(__file__).resolve().parent))
import board_share as lab
from test_stream import candidate


def mock(start, mode):
    base = "base" if mode == "base" else "rated"
    text = candidate(start, base)
    label = mode if mode in lab.History.rated_base_modes else "original"
    text = text.replace(f"NEXT {start+1} {base}", f"NEXT {start+1} {mode}")
    text = text.replace("IGPU STREAM ", f"IGPU SHARE name={label} panels={lab.PANELS[mode]}\nIGPU STREAM ")
    return (text.replace("inputs=65536", "inputs=131072")
            .replace("bytes=250118144", "bytes=250183680")
            .replace("limit=336 ", f"limit={lab.History.limits[mode]} "))


def replay(count):
    h = lab.History()
    for i, mode in enumerate(lab.ORDER[:count]):
        lab.session.replay(mock(i, mode), h)
    return h


class TestShare(unittest.TestCase):
    def test_full_chain(self):
        h = replay(24)
        self.assertEqual((h.last, len(h.rates)), (24, 24))
        self.assertEqual(h.available(), list(lab.PANELS))
        self.assertEqual([r[1] for r in h.runs], list(lab.ORDER))
        with contextlib.redirect_stdout(io.StringIO()):
            h.report()
        with self.assertRaises(ValueError):
            lab.session.replay(mock(24, "base"), h)

    def test_fail_closed(self):
        for a,b in [("inputs=131072", "inputs=65536"), ("bytes=250183680", "bytes=250118144"),
                    ("SHARE name=ratedpair", "SHARE name=original"), ("panels=2,2,2,2", "panels=1,2,2,2"),
                    ("restored=06000000", "restored=00000000"), ("RATE name=", "OTHER name="),
                    ("limit=336 ", "limit=112 "), ("unchanged=1", "unchanged=0")]:
            h = replay(3)
            text = mock(3, "ratedpair")
            self.assertIn(a,text)
            with self.subTest(field=a), self.assertRaises(ValueError):
                lab.session.replay(text.replace(a,b),h)
        h = replay(1)
        with self.assertRaises(ValueError):
            lab.session.replay(mock(1, "ratedpair"), h)
        with self.assertRaises(ValueError):
            lab.session.replay(mock(1, "rated"), lab.History())

    def test_reject_other_profiles(self):
        with self.assertRaises(ValueError):
            lab.session.replay(candidate(0, "base"), lab.History())
        with self.assertRaises(ValueError):
            lab.session.replay(mock(0, "base"), lab.stream.History())
        h = lab.session.replay(mock(0, "base").replace("guc=00000001", "guc=00000002"), lab.History())
        self.assertEqual(h.available(), ["base"])


if __name__ == "__main__":
    unittest.main()

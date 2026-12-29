"""Offline regression tests with the complete direct-LAN transcript."""
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
import measure
import test_probe

HERE = Path(__file__).resolve().parent
TEXT = (HERE/"board-8.log").read_text()


class SpeedTests(unittest.TestCase):
    def test_log_reservation(self):
        with TemporaryDirectory() as tmp:
            path = Path(tmp) / "board.log"
            with self.assertRaises(TimeoutError):
                with measure.wire_log(path):
                    raise TimeoutError()
            self.assertFalse(path.exists())
            with self.assertRaises(TimeoutError):
                with measure.wire_log(path) as f:
                    f.write("partial")
                    raise TimeoutError()
            with self.assertRaises(FileExistsError):
                with measure.wire_log(path):
                    self.fail("should not overwrite")
            self.assertEqual(path.read_text(), "partial")
            with measure.wire_log(Path(tmp) / "new") as f:
                Path(f.name).unlink()
                Path(f.name).write_text("other")
            self.assertEqual((Path(tmp) / "new").read_text(), "other")

    def test_vm_and_scan(self):
        test_probe.replay((HERE/"vm8.log").read_text(), "vm", full=True)
        test_probe.replay((HERE/"scan-8.log").read_text(), "scan")

    def test_hardware(self):
        rows = measure.replay(TEXT)
        obs, tsc, gpu, elapsed = measure.verify(rows)
        self.assertEqual(len(obs), 4)
        self.assertTrue(all(len(r) == 12 for r in obs))
        self.assertAlmostEqual(obs[1]["base64"], 27.4236, places=4)
        self.assertAlmostEqual(obs[3]["hot16"], 8.3770, places=4)
        self.assertAlmostEqual(elapsed, 979.462, places=3)
        self.assertTrue(2995 < tsc/1000 < 2996 and 19 < gpu/1000 < 20)

    def test_corruption(self):
        for a, b in [
            ("SEND head 194510848", "SEND head 194510849"),
            ("slots=40", "slots=41"), ("reserved=114", "reserved=115"),
            ("unchanged=1", "unchanged=0"), ("restored=1\n", "restored=0\n"),
            ("crc=be348dd9", "crc=be348dd8"), ("crc=1145132b", "crc=1145132a"),
            ("shader=base336", "shader=base64"), ("rows=151936", "rows=151935"),
            ("begin=0000000e4b2e02a1", "begin=0000000e4b2e02a2"),
            ("stamp=0000000e4b35f6da", "stamp=0000000e4b35f75e"),
            ("sum=2796", "sum=2797"), ("count=233", "count=232"),
            ("missing=0", "missing=1"), ("low=12", "low=13 low=12"),
            ("drained=1", "drained=0"), ("fault=00000000", "fault=00000001"),
            ("tail=00003a00", "tail=00003900"),
            ("IGPU OK head", "IGPU STOP head-guard"), ("BYE\n", "NO\n"),
        ]:
            with self.subTest(field=a):
                self.assertIn(a, TEXT)
                with self.assertRaises(ValueError):
                    measure.replay(TEXT.replace(a, b, 1))


if __name__ == "__main__":
    unittest.main()

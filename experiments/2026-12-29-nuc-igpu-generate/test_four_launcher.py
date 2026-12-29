"""Mac launcher tests. Use a disposable shell client, never a real network."""
from pathlib import Path
import sys
import unittest

sys.path.insert(0,str(Path(__file__).resolve().parent.parent/"2026-12-28-nuc-3b-code"))
import test_launcher as cpu

OPTIONS = cpu.SUPPORTED + " -resident-crc -four-groups"


class GPU(unittest.TestCase):
    setUp = cpu.Launcher.setUp
    invoke = cpu.Launcher.invoke

    def test_explicit(self):
        self.model.unlink()
        for flags in ((), ("--code",)):
            calls = self.invoke("--gpu4", *flags, options=OPTIONS)
            self.assertIn("--four-groups 640", calls[-1])
            self.assertNotIn("--model", calls[-1])
            self.assertNotIn("--four-groups", self.invoke(*flags, options=OPTIONS)[-1])

    def test_requires_prepared(self):
        for state in ("none scalar", cpu.CACHED.replace("pool4","pool3"),
                      cpu.CACHED.replace("1ef377ed","00000000")):
            lines = self.invoke("--gpu4", cached=state, options=OPTIONS, status=1)
            self.assertEqual(len(lines), 2)
            self.assertFalse((self.root / "checked").exists())
        for remove in ("-four-groups", "-resident-crc"):
            lines = self.invoke("--gpu4", options=OPTIONS.replace(remove, ""), status=1)
            self.assertEqual(len(lines), 1)

    def test_arguments(self):
        for flag in ("--help", "--check", "--gpu4", "--model", "--four-groups"):
            self.assertEqual(self.invoke("--gpu4", flag, status=2, options=OPTIONS), [])


if __name__ == "__main__":
    unittest.main()

"""Guard against changing other SENDs or accepting overlapping lines."""
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import audit_access as a


class AccessTests(unittest.TestCase):
    def test_layout(self):
        for striped in (False, True):
            a.tile(striped)
            for reads in [((0, 128), (64, 128), (256, 64)),
                          ((0, 128), (128, 128), (256, 32)), a.READS[:2]]:
                with self.assertRaises(ValueError):
                    a.tile(striped, reads)
        self.assertEqual(a.ownership(), (3038720, 0, 1, 1))
        self.assertEqual(a.ownership(4095), (1310720, 1310720, 2, 3))
        self.assertEqual(a.ownership(copies=2), (3038720, 3038720, 2, 2))

    def test_shared_activations(self):
        self.assertEqual([len(a.activation(n)) for n in range(1, 5)], [96, 192, 320, 384])
        self.assertEqual(len(set.union(*(a.activation(1, p) for p in range(4)))), 384)
        with self.assertRaises(ValueError):
            a.activation(4, 1)

    def test_exact_sends(self):
        for n in range(1, 5):
            src = a.reuse.speed.source("BLOCK16") if n == 1 else a.reuse.source(n)
            new = a.change(src)
            self.assertEqual(sum(x != y for x, y in zip(src, new)), 3)
            for s in a.SENDS:
                with self.assertRaises(ValueError):
                    a.change(src.replace(s, ""))
                with self.assertRaises(ValueError):
                    a.change(src + s + "\n")

    def test_machine_and_decode_must_agree(self):
        ref = [s + " {@1,$0}" for s in a.SENDS] + ["input send"]
        dec = [s.replace("ff ", "fd ") for s in ref]
        before = bytearray(64)
        for i in range(3):
            before[16*i + 10] = 0xfe
        after = before.copy()
        for i in range(3):
            after[16*i + 10] = 0xfa
        self.assertEqual(a.compare(before, ref, after, dec), ref)
        for bit in (0, 81, 82, 127, 511):
            bad = after.copy()
            bad[bit//8] ^= 1 << (bit % 8)
            with self.assertRaises(ValueError):
                a.compare(before, ref, bad, dec)
        for i in range(4):
            bad = dec.copy()
            bad[i] += " {$1}"
            with self.assertRaises(ValueError):
                a.compare(before, ref, after, bad)


if __name__ == "__main__":
    unittest.main()

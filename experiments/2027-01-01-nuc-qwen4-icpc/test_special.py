"""Regression checks and optional replay of the unmodified judge archives."""

from pathlib import Path
import sys
import unittest
from zipfile import ZipFile

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from special import SPECIAL, check

DATA = HERE.parents[1] / "build/nuc/qwen-moe/smp/icpc1"


class Special(unittest.TestCase):
    def witnesses(self, problem, data, expected, alternative, *bad):
        self.assertTrue(check(problem, data, expected, expected))
        self.assertTrue(check(problem, data, expected, alternative))
        for value in (b"", b"\xff", expected + b" extra", *bad):
            with self.subTest(value=value[:50]):
                self.assertFalse(check(problem, data, expected, value))

    def test_village(self):
        self.witnesses("2022E", b"2 2 00 00 0 0", b"Yes -- --", b"Yes ++ ++",
                       b"Yes +- --", b"Yes ++ --", b"Yes !! --", b"Yes + ++", b"No")

    def test_seats(self):
        original = b"1 2 3 4\n5 6 7 8\n9 10 11 12\n13 14 15 16"
        valid = b"6 8 5 7\n14 16 13 15\n2 4 1 3\n10 12 9 11"
        self.witnesses("2023C", b"4\n" + original + b"\n0", valid,
                       b"\n".join(reversed(valid.splitlines())), original,
                       valid.replace(b"\n", b" "), valid.replace(b"16", b"1"),
                       valid.replace(b"16", b"17"), valid.replace(b"16", b"0"))

    def test_houses(self):
        self.witnesses("2024E", b"2 1 1 0", b"Yes 1 0 0 1", b"Yes 0 1 1 0",
                       b"Yes 0 0 1 1", b"Yes 1 2 1 1", b"Yes 1 1 1 -1", b"No")

    def test_cards(self):
        self.witnesses("2024G", b"2 1 1 0", b"Yes 1 0 0 1", b"Yes 0 1 1 0",
                       b"Yes 1 1 0 0", b"Yes 0 1 0 1", b"Yes 01 0 0 1",
                       b"Yes 1000000001 -1000000000 -1000000000 1000000001")

    def test_flights(self):
        self.witnesses("2025E", b"4 1 1 1 1 2 2 0", b"yes 2 3 4", b"yes 3 2 4",
                       b"yes 2 4 3", b"yes 4 2 3", b"yes 2 2 4", b"yes 2 3 -1",
                       b"yes 2 3", b"yes 2 3 1_0", b"no")

    def test_dogs(self):
        self.witnesses("2025F", b"2 ab ba 2 aa bb 0", b"yes A no", b"yes ABA no",
                       b"yes AB no", b"yes B no", b"yes X no", b"yes A yes A",
                       b"yes " + b"AB" * 5000 + b"A no")

    def test_absolute_and_relative_boundaries(self):
        for problem, exponent in (("2022G", 8), ("2024I", 9), ("2026I", 4), ("2026J", 4)):
            def at(unit):
                return f"{unit}e-{exponent} {10**exponent + unit}e-{exponent - 2}".encode()

            with self.subTest(problem=problem):
                self.assertTrue(check(problem, b"", b"0 100", at(1)))
                self.assertFalse(check(problem, b"", b"0 100", at(2)))
                self.assertFalse(check(problem, b"", b"0 100", b"0 " + at(2).split()[1]))

    def test_invalid_numbers(self):
        for value in (b"NaN", b"Inf", b"-Infinity", b"1e1000000000", b"1_0",
                      b"1.0.0", b"\xff", b"10 10", b"", b"0" * 5000 + b"10"):
            with self.subTest(value=value[:50]):
                self.assertFalse(check("2026I", b"", b"10", value))

    @unittest.skipUnless((DATA / "2022.zip").exists(), "official data not present")
    def test_official(self):
        counts = {}
        for problem in sorted(SPECIAL):
            year, letter = problem[:4], problem[4]
            with ZipFile(DATA / f"{year}.zip") as archive:
                pattern = f"data/{letter}" if year == "2022" else f"judgedata/{letter}/"
                if year == "2026":
                    pattern = f"{letter}/"
                answers = [f for f in archive.namelist()
                           if f.startswith(pattern) and f.endswith(".ans")]
                counts[problem] = len(answers)
                for answer in answers:
                    with self.subTest(year=year, answer=answer):
                        data = archive.read(answer[:-4] + (".in" if year >= "2025" else ""))
                        ref = archive.read(answer)
                        self.assertTrue(check(problem, data, ref, ref))
                        self.assertFalse(check(problem, data, ref, ref + b" extra"))
                        self.assertFalse(check(problem, data, ref, b""))
        self.assertEqual(counts, {
            "2022E": 4, "2022G": 4, "2023C": 4, "2024E": 4, "2024G": 4, "2024I": 4,
            "2025E": 2, "2025F": 2, "2026I": 11, "2026J": 47,
        })


if __name__ == "__main__":
    unittest.main()

"""Mutations must invalidate a timing run even when the displayed code is unchanged."""
from contextlib import redirect_stdout
from io import StringIO
import re
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

from audit import A, HERE, LEGACY, check, parse
from report import compare


class TraceAudit(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.raw = (HERE / "old.log").read_text()
        cls.original = list(parse(HERE / "old.log", "dev", A, "", False))
        assert len(cls.original) == 10

    def test_mutations(self):
        def flip(match):
            return match[1] + f"{int(match[2],16)^1:08x}"

        for pattern, replacement in (
            (r"(TOKEN \d+ \d+ )(\w{8})", flip),
            (r"(TOKEN \d+ \d+ \w{8} )(\w{8})", flip),
            (r"(TOKEN \d+ )\d+ ", r"\g<1>42 "),
            (r"(TOKEN .*? )606060\n", r"\g<1>606061\n"),
            (r"INPUT 151644 ", "INPUT 151643 "),
            (r"PREFIX 52", "PREFIX 51"),
            (r"DONE eos", "DONE limit"),
            (r"STATS 0 0 \d+ 0", "STATS 0 0 1 0"),
            (r"AVX2 (\d+) (\d+) \d+", r"AVX2 \1 \2 0"),
            (r"DETACHED", "ERROR"),
        ):
            with self.subTest(pattern=pattern), TemporaryDirectory() as d:
                mutated = re.sub(pattern, replacement, self.raw, count=1)
                self.assertNotEqual(self.raw, mutated)
                path = Path(d) / "trial.log"
                path.write_text(mutated)
                with self.assertRaises(AssertionError):
                    check(self.original, list(parse(path, "dev", A, "", False)))

    def test_identical_replays_never_claim_a_speedup(self):
        with TemporaryDirectory() as d:
            for order in (1, 2):
                log = LEGACY / f"large-fresh-B-{order}.log"
                for tag in "AW":
                    (Path(d) / f"{tag}{order}.log").write_bytes(log.read_bytes())
            with redirect_stdout(StringIO()) as out:
                compare(Path(d), A, "", "legacy")
            lines = out.getvalue().splitlines()
            self.assertEqual(lines[-1], "decision=no-speedup")
            self.assertIn("same_as_legacy_1=true passed_functions=[8]", lines)
            self.assertIn("paired_question_bootstrap_p025_p975=1.0000,1.0000", lines)


if __name__ == "__main__":
    unittest.main()

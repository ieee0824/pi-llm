"""Test extraction, score aggregation, and inert rendering without a NUC."""
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from bench import source
from report import summary
from scorecard import write


class ReportTests(unittest.TestCase):
    def test_source(self):
        self.assertEqual(source("print(5)"), "print(5)\n")
        self.assertEqual(source("intro\n```python\n1\n```\n```\n2\n```"), "1\n")
        self.assertEqual(source("```python3\r\nif x:\n  "), "if x:\n  \n")
        self.assertEqual(source("答え\n```\nif x:\n    print(4)\n```"), "if x:\n    print(4)\n")
        self.assertEqual(source("  broken = ["), "  broken = [\n")

    def test_scorecard(self):
        row = dict(problem="2022A", title="title", verdict="AC", sample="AC", passed=4,
                   cases=4, failed_file="", input_tokens=900, visible=40, limit_hit=False,
                   first_s=55, decode_s=3, wall_s=60, proposed=20, accepted=19)
        other = dict(row, problem="2022D", verdict="WA", limit_hit=True,
                     failed_file="data/D4", passed=3, visible=1024, decode_s=101, wall_s=170)
        rows = [row, other]
        total = summary(rows)
        self.assertEqual(total["solved"], 1)
        self.assertEqual(total["sample"], 2)
        self.assertEqual(total["limit"], 1)
        self.assertEqual(total["tps"], round((39 + 1023) / 104, 3))
        stats = {"all": total, "2022": total, "AB": summary([row]), "other": summary([other])}
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "scores.html"
            write(path, stats, rows, {"2022A": "print(1)", "2022D": "</code><script>test</script>"})
            output = path.read_text()
            self.assertIn('href="#p2022D"', output)
            self.assertIn('<details id="p2022D">', output)
            self.assertNotIn("<script>test", output)
            self.assertIn("&lt;script&gt;test", output)


if __name__ == "__main__":
    unittest.main()

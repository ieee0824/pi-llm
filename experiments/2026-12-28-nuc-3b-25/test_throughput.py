"""Check units, repeated questions and the unchanged historical workload."""
import csv
from decimal import Decimal
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

import joint
import throughput as speed


class Throughput(unittest.TestCase):
    def test_pool_intervals_instead_of_averaging_rates(self):
        g=speed.totals([(3,2,Decimal(1),Decimal(2)),(3,2,Decimal(3),Decimal(4))])
        self.assertEqual(g["predictions_per_s"], Decimal("1.5"))
        self.assertEqual(g["tokens_per_s"], 1)
        self.assertEqual(g["full_tokens_per_s"], 1)

    def test_mismatch_or_missing_repeat(self):
        parent=speed.PREFIX+"3b-25/board/history"
        with TemporaryDirectory() as td:
            out=Path(td)/parent
            out.mkdir(parents=True)
            source=speed.ROOT/parent/"answers.csv"
            with source.open() as f:
                rows=list(csv.DictReader(f))
            def write():
                with (out/"answers.csv").open("w", newline="") as f:
                    w=csv.DictWriter(f, fieldnames=rows[0])
                    w.writeheader()
                    w.writerows(rows)
            write()
            data=list(speed.report(Path(td)))
            self.assertEqual(data[-1]["tokens_per_s"],Decimal("22.419222"))
            self.assertEqual(data[-1]["continued"],948)
            self.assertEqual(data[-1]["visible"],924)
            pooled = list(joint.rows(Path(td)))
            self.assertEqual(len(pooled), 2)
            self.assertEqual(pooled[1]["tokens_per_s"], "22.419222")
            self.assertEqual(pooled[1]["out_margin_s"], "-4.254633")
            self.assertTrue(Decimal(pooled[1]["out_loo_min"]) < Decimal(pooled[1]["tokens_per_s"]) <
                            Decimal(pooled[1]["out_loo_max"]))
            digest=rows[0]["digest"]
            rows[0]["digest"]="00"*32
            write()
            with self.assertRaises(AssertionError):
                list(speed.report(Path(td)))
            rows[0]["digest"]=digest
            rows.pop()
            write()
            with self.assertRaises(AssertionError):
                list(speed.report(Path(td)))
            with self.assertRaises(AssertionError):
                list(joint.rows(Path(td)))


if __name__=="__main__":
    unittest.main()

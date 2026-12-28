"""Check controls, acceptance, independent matching and verdicts without weights."""
from pathlib import Path
import struct
import tempfile
import unittest
import score as s


def as_text(rows):
    old=s.p.read_heads(rows)
    lines=["HISTORY BEGIN"]
    for q,seq in rows.items():
        for j,step in enumerate(seq):
            if step.token>=151643:
                lines.append(f"STOP {q} {j}")
            else:
                token,score=old[q,j][0]
                bits=struct.pack("!f",score).hex()
                lines.append(f"ROW {q} {j}"+f" {token} {bits}"*9)
    lines.append("HISTORY END 717")
    return "\n".join(lines)+"\n"


class Targets(unittest.TestCase):
    def test_baseline(self):
        steps=s.p.load()
        with tempfile.TemporaryDirectory() as folder:
            path=Path(folder)/"mock.log"
            path.write_text(as_text(steps))
            rows,per_question=s.compute(s.read(path,steps))
            self.assertEqual((len(rows),len(per_question)),(81,90))
            for row in rows:
                self.assertEqual(row["ratio_tn"],1)
                self.assertEqual(row["ratio_old"],1)
                if row["cut"]==50:
                    self.assertEqual(row["pps"],23.094306)
                    self.assertEqual(row["hits"],235)
            self.assertTrue(all(r["eligible"]==0 for r in s.summarize(rows)))

    def test_bad_reference(self):
        steps=s.p.load()
        lines=as_text(steps).splitlines()
        first=lines[1].split()
        first[3:5]=["123","3f800000"]
        lines[1]=" ".join(first)
        with tempfile.TemporaryDirectory() as folder:
            path=Path(folder)/"bad.log"
            path.write_text("\n".join(lines))
            with self.assertRaises(AssertionError):
                s.read(path,steps)

    def test_fee(self):
        a,b=s.COSTS
        self.assertAlmostEqual(s.cost((10,3,2)),10*a+3*b)
        self.assertAlmostEqual(s.cost((10,3,2),0),13*a)
        self.assertAlmostEqual(s.cost((10,3,2),1.5),10*a+3*(b+.5*(b-a)))

    def test_rule(self):
        def run(a,b,c):
            return s.decide([dict(ratio_tn=v,min_tn=c) for v in (a,b)],"tn")
        self.assertEqual(run(1.02,1.05,1.01),"yes")
        self.assertEqual(run(1.02,1.05,1.0),"open")
        self.assertEqual(run(1.0,1.08,1.0),"open")
        self.assertEqual(run(1.01,1.02,1.005),"open")
        self.assertEqual(run(.97,.99,.9),"no")


if __name__=="__main__":
    unittest.main()

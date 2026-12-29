"""Replay the actual Go warm-up transcript and reject inconsistent replies."""
from pathlib import Path
import re
import sys
import unittest

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
import terminal as t


class ClientTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.log=(HERE/"runs/warm/1N.log").read_bytes()
        cls.questions,cls.limit,cls.expected=t.cases("warm")
        cls.profile=t.locked()

    def parse(self,log):
        sample,=list(t.parse(log,"N",self.questions,self.profile))
        return t.core.verify_generation(sample,[],self.expected[1],self.questions[0][2],
                                        self.limit,"znext",False)[0]

    def test_archived(self):
        self.assertEqual(self.parse(self.log)["n"],33)

    def test_profile(self):
        original=b"AUX "+self.profile["aux"].encode()
        for substitute in (b"AUX plain-mix", b"AUX off", b"ERROR aux"):
            with self.subTest(substitute=substitute),self.assertRaises(ValueError):
                self.parse(self.log.replace(original,substitute))

    def test_timings(self):
        for field,value in [(b"NUC request first_s",b"100"),(b"total_s",b"0.01"),
                            (b"predictions_per_s",b"1"),(b"reused",b"1")]:
            changed,n=re.subn(field+rb"=[0-9.]+",field+b"="+value,self.log)
            self.assertEqual(n,1)
            with self.subTest(field=field),self.assertRaises(ValueError):
                self.parse(changed)

    def test_scores_and_state(self):
        for key,field in [(b"TOKEN",4),(b"VSTATE",6),(b"AVX2",3)]:
            lines=self.log.splitlines()
            i=next(i for i,l in enumerate(lines) if l.startswith(key+b" "))
            cells=lines[i].split()
            if key==b"TOKEN":
                cells[field]=("%08x"%(int(cells[field],16)^1)).encode()
            else:
                cells[field]=str(int(cells[field])^1).encode()
            lines[i]=b" ".join(cells)
            with self.subTest(key=key),self.assertRaises(ValueError):
                self.parse(b"\n".join(lines)+b"\n")

    def test_extra_response(self):
        with self.assertRaises(ValueError):
            self.parse(self.log+b"DETACHED\n")


if __name__=="__main__":
    unittest.main()

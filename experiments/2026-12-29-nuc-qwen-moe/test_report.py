"""Synthetic protocol replay, including interrupted and missing acknowledgments."""
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0,str(Path(__file__).resolve().parent))
import report
import measure


class Report(unittest.TestCase):
    def test_cursor_and_resume(self):
        with tempfile.TemporaryDirectory() as folder, patch.multiple(
                report,CHUNK=32,COUNT=3,TOTAL=66,FRAME=8):
            path=Path(folder)/"transfer.log"
            def check(lines,attempts=3):
                path.write_text("\n".join(lines)+"\n")
                self.assertEqual(report.receipt([path]),
                                 dict(bytes=66,verified_chunks=3,send_requests=attempts))
            def status(n):
                return f"Q4 STATUS 1 1 {n} 3 {min(66,n*32)} 66 1 0"
            def send(i):
                start=i*32
                end=min(66,start+32)
                return [f"Q4 SEND {i} {end-start}",
                        *(f"Q4 RECEIVED {min(n+8,end)}" for n in range(start,end,8)),
                        f"Q4 STORED {i} {end}"]
            first=[status(0),*send(0)]
            rest=[*send(1),*send(2),status(3)]
            check(first+rest)
            check(first+send(1)[:3]+[status(1)]+rest,4)
            check(first[:-1]+[status(1)]+rest)
            check(first[:-2]+[status(1)]+rest)
            check(first+rest[:-3]+[status(3)])
            for invalid in [first[:-3]+[status(1)]+rest,first+rest[1:],first+rest[:-1],
                            first+[status(0)]+rest,first+["ERROR Q4 checksum"]+rest,
                            first+["Q4 RECEIVED 33"]+rest]:
                with self.assertRaises(ValueError):
                    check(invalid)

    def test_wire_and_timing(self):
        state=report.STATE
        log=["READY pillm-nuc/1",state,"Q4 CHECK 80 1",state,
             "> Q4 ASK 3 1 7 9","Q4 START 2 3","Q4 INPUT 0",
             "Q4 TOKEN 1 1 2 40000000 3f800000",
             "Q4 TOKEN 2 3 2 40000000 3f800000",
             "Q4 TOKEN 3 248046 2 40000000 3f800000",
             "Q4 END 3 1 3","Q4 DONE",state,
             "Q4 MEMORY 491 32897839104 1 8192 4096","> DETACH","DETACHED"]
        data=dict(tokens=[[a,2,"40000000","3f800000"] for a in (1,3,248046)],
                  eog=True,input=[7,9],limit=3,calls=3,
                  memory=dict(allocated_bytes=32897839104,free_bytes=8192,largest_bytes=4096),
                  received_s=[4.,4.25,4.5],total_s=4.6)
        report.check_wire(data,log)
        for index in [1,2,4,6,7,8,9,10,11,13,15]:
            with self.assertRaises(ValueError):
                report.check_wire(data,log[:index]+log[index+1:])
        times=measure.timing(data)
        self.assertEqual((times["visible"],times["tps"],times["display_tps"],
                          times["predictions_per_s"]),(2,2.,4.,4.))
        for bad in ([4.,4.,5.],[4.,3.,5.],[4.,5.],[4.,4.25,float("nan")]):
            with self.assertRaises(ValueError):
                measure.timing(dict(data,received_s=bad))
        self.assertIsNone(report.spread([None,None,None]))
        self.assertEqual(report.spread([1.,3.,2.])["median"],2.)


if __name__=="__main__":
    unittest.main()

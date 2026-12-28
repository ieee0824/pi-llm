"""No machine needed. Synthetic counter replies plus the real old timing data."""
import csv
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

from attention_board import (STEPS, SINGLE, MODES, m, s, receipts, measured_bursts, micro, locked)


def fixture(mode,groups,keys,saves,checked,failed=0):
    row=f"ATTNSTATS {mode} {groups} {keys} {saves} {checked} {failed}"
    return f"> ATTENTION {mode}\n> {row}\nNUC {row}\n"


class TestBoard(unittest.TestCase):
    def test_receipts(self):
        row=dict(inputs=44,reuse=0,n=16,proposed=8,hits=6)
        receipts(fixture("check-sse",4392,135720,0,4497408),"check-sse",[row],32)
        receipts(fixture("soft",4392,135720,4392,0),"soft",[row],32)
        receipts(fixture("ref",0,0,0,0),"ref",[row],32)
        for args in [(4392,135720,4391,4497408),(4392,135720,4392,4497407),
                     (4392,135719,4392,4497408),(4392,132000,4392,4497408),
                     (4392,135720,4392,4497408,1),(4391,135720,4391,4496384)]:
            with self.assertRaises(AssertionError):
                receipts(fixture("check-zmm",*args),"check-zmm",[row],32)

    def test_prior_single(self):
        tasks,limit,refs=s.prompts("dev")
        root=STEPS/"widths"
        for trial,direction in enumerate((1,-1),1):
            qs=tasks[::direction]
            path=root/f"{trial}-1-100-single.log"
            text=path.read_text()
            rows=s.parse(text,qs,limit,refs,trial,*SINGLE,False)
            for r in rows:
                n=r["inputs"]+r["n"]-1
                start=r["reuse"]
                r.update(attention="sse",key_visits=36*(n*(n+1)-start*(start+1)))
            items=measured_bursts(qs,rows,path.with_suffix(".times"))
            self.assertEqual(len(items),298)
            rows[0]["key_visits"]-=72
            with self.assertRaises(AssertionError):
                measured_bursts(qs,rows,path.with_suffix(".times"))

    def test_micro(self):
        class Fixture:
            def __init__(self,broken):
                self.broken=broken
                self.output={}
            def query(self,name,opts,cmds):
                self.assertion=len(cmds)==130 and cmds[0]==cmds[-1]=="/vstate"
                lines=[]
                for cmd in cmds:
                    if cmd=="/vstate":
                        lines.append("> VSTATE 1 0 1 0 231 743 228 2688")
                        continue
                    _,mode,n=cmd.split()
                    n=int(n)
                    reps=(8191+n)//n
                    saves=reps+1 if mode in ("zmm","soft") else 0
                    cost=(4-MODES.index(mode))*reps*n
                    if self.broken and mode=="zmm":
                        saves-=1
                    row=f"ATTNMICRO {mode} {n} {reps} {cost} {2048+16*n} {saves}"
                    lines.extend(["> "+row,"NUC "+row])
                return "\n".join(lines)
            def table(self,name,rows):
                self.output[name]=m.csv_text(rows)
        case=Fixture(False)
        micro(case)
        self.assertTrue(case.assertion)
        self.assertEqual(len(case.output["micro-raw"].splitlines()),129)
        rows=list(csv.DictReader(case.output["micro"].splitlines()))
        self.assertEqual(len(rows),16)
        self.assertTrue(all(float(r["paired_median"])==4 for r in rows if r["mode"]=="soft"))
        with self.assertRaises(AssertionError):
            micro(Fixture(True))

    def test_locked_uses_only_development(self):
        with TemporaryDirectory() as td:
            root=Path(td)
            (root/"policy").mkdir()
            (root/"policy/summary.csv").write_text(
                "port,draft,trial,continued,pps\na,one,all,1414,21\nb,two,all,1414,22\n"
                "c,three,1,707,40\nc,three,all,1414,19\nd,four,all,1414,22\n")
            self.assertEqual(locked(root),("b","two"))


if __name__=="__main__":
    unittest.main()

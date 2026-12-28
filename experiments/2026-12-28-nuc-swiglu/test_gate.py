"""Use only old transcripts or synthetic protocol replies, never the NUC."""
import csv
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

from gate_board import a, s, m, MODES, locked, micro, receipts, run, verdict


class Fixture:
    live = False
    def __init__(self):
        self.output = {}

    def table(self, name, rows):
        self.output[name] = m.csv_text(rows)


class TestGate(unittest.TestCase):
    def test_counts(self):
        row = dict(inputs=44, reuse=12, n=16, proposed=8, hits=6)
        n = (44-12+15+8-6)*36
        def check(mode, count, saves, compared, failed=0):
            r = f"GLUSTATS {mode} {count} {saves} {compared} {failed}"
            receipts(f"SWIGLU {mode}\n> {r}\nNUC {r}\n", mode, [row])
        for name in MODES:
            check(name, 0 if name=="ref" else n, n if name=="wide" else 0, 0)
        check("check-wide", n, n, n*11008)
        check("check-sse", n, 0, n*11008)
        for args in [(n+36,n,n*11008), (n,n-1,n*11008), (n,n,n*11008-1), (n,n,n*11008,1)]:
            with self.assertRaises(AssertionError):
                check("check-wide", *args)
        with self.assertRaises(AssertionError):
            receipts("SWIGLU ref\n> GLUSTATS ref 0 0 0 0", "ref", [row])

    def test_micro(self):
        class Micro(Fixture):
            def query(self, name, opts, commands):
                assert len(commands)==26 and commands[0]==commands[-1]=="/vstate"
                data=[]
                for cmd in commands:
                    if cmd=="/vstate":
                        data.append("> VSTATE 1 0 1 0 231 743 228 2688")
                        continue
                    k=cmd.split()[1]
                    ticks=(3-MODES.index(k))*36*11008
                    saves=37 if k=="wide" else 0
                    if self.bad and k=="wide":
                        saves-=1
                    row=f"GLUMICRO {k} 36 {ticks} 407296 {saves}"
                    data.extend(["> "+row, "NUC "+row])
                return "\n".join(data)
        cap=Micro()
        cap.bad=False
        micro(cap)
        raw=list(csv.DictReader(cap.output["micro-raw"].splitlines()))
        self.assertEqual([r["swiglu"] for r in raw], list(MODES+MODES[::-1])*4)
        summary=list(csv.DictReader(cap.output["micro"].splitlines()))
        self.assertEqual([float(r["paired_median"]) for r in summary], [1,1.5,3])
        cap.bad=True
        with self.assertRaises(AssertionError):
            micro(cap)

    def test_dev_replay(self):
        # Retain the old single-position tokens/timing. Insert only synthetic
        # gate and attention receipts to exercise the combined recording path.
        class Sessions(Fixture):
            def query(self, name, opts, cmds):
                assert opts[opts.index("--attention")+1]=="ref"
                gate=opts[opts.index("--swiglu")+1]
                assert cmds.count("/glustats")==cmds.count("/attnstats")==4
                trial=int(name.split("/")[1][0])
                path=a.STEPS/f"widths/{trial}-1-100-single.log"
                text=path.read_text()
                tasks,limit,refs=s.prompts("dev")
                rows=s.parse(text,tasks[::1 if trial==1 else -1],limit,refs,trial,*a.SINGLE,False)
                dest=self.root/(name+".times")
                dest.parent.mkdir(exist_ok=True,parents=True)
                dest.write_bytes(path.with_suffix(".times").read_bytes())
                output=[]
                for line in text.splitlines():
                    output.append(line)
                    if line.startswith("PORT "):
                        output.extend(["ATTENTION ref","SWIGLU "+gate])
                    if line.startswith("NUC panels "):
                        r=rows.pop(0)
                        n=(r["inputs"]-r["reuse"]+r["n"]-1)*36 if gate=="wide" else 0
                        for stat in ("ATTNSTATS ref 0 0 0 0 0", f"GLUSTATS {gate} {n} {n} 0 0"):
                            output.extend(["> "+stat,"NUC "+stat])
                assert not rows
                return "\n".join(output)+"\n"
        cap=Sessions()
        with TemporaryDirectory() as td:
            cap.root=Path(td)
            groups=run(cap,"dev",[(*a.SINGLE,"ref",v) for v in ("ref","wide")])
        self.assertEqual([len(g) for g in groups.values()],[8,8])
        self.assertEqual(len(cap.output["dev/bursts"].splitlines()), 2*596+1)
        contrast,=csv.DictReader(cap.output["dev/contrasts"].splitlines())
        self.assertEqual(contrast["verdict"],"hold")
        self.assertEqual(float(contrast["both"]),1)

    def test_grading(self):
        self.assertEqual(verdict(1.009,1.011,1.010),"supported")
        self.assertEqual(verdict(1.009,1.011,1.0099999),"hold")
        self.assertEqual(verdict(1.1,0.99,1.05),"hold")
        self.assertEqual(verdict(0.996,0.999,0.997),"against")

    def test_locked(self):
        with TemporaryDirectory() as td:
            root=Path(td)
            (root/"dev").mkdir()
            path=root/"dev/summary.csv"
            p,d=s.CONTROL
            data="port,draft,attention,trial,continued,pps\n"
            data+=f"{p},{d},ref,1,298,50\n{p},{m.ONE},sse,all,596,45\n"
            for name,speed in zip(a.MODES,(20,21,23,22),strict=True):
                data+=f"{p},{d},{name},all,596,{speed}\n"
            path.write_text(data)
            self.assertEqual(locked(root),"zmm")
            path.write_text(data.replace(",596,23",",298,23"))
            with self.assertRaises(AssertionError):
                locked(root)


if __name__=="__main__":
    unittest.main()

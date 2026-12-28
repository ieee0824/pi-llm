"""Generate synthetic wire messages locally. Never open sockets or run model code."""
from contextlib import redirect_stdout
import io
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

import threshold as t
import cost
from test_ports import synthetic


class ThresholdTests(unittest.TestCase):
    def test_width_costs(self):
        rows = [dict(single_passes=x, double_passes=y, decode_s=x*.06 + y*.09)
                for x,y in [(40, 30), (22, 43), (35, 31)]]
        times = cost.fit(rows)
        self.assertAlmostEqual(times[0], .06)
        self.assertAlmostEqual(times[1], .09)
        self.assertAlmostEqual(cost.time_at(rows[2], times), rows[2]["decode_s"])
        with self.assertRaises(ValueError):
            cost.fit([rows[0]]*2)

    def test_cost_fit_ignores_confirmation_time(self):
        def sample(percent, trial, scale=1):
            singles, doubles = 1000-3*percent, 2*percent
            return dict(kernel=t.KERNEL, port=t.case(percent)[1], trial=trial,
                        continued=1000, single_passes=singles, double_passes=doubles,
                        proposed=doubles, hits=percent, decode_s=scale*(singles*.06+doubles*.09))
        dev = [sample(p, i) for p in t.ORDER for i in (1, 2)]
        hold = [sample(p, 1, 2) for p in (80, 50)]
        with patch.object(t.compare, "aggregate", side_effect=lambda rows: rows):
            tables = [("dev", dev), ("confirm", hold)]
            fits = list(cost.tables(tables, "fits"))
            estimates = list(cost.tables(tables, "estimates"))
        self.assertEqual(len(fits), 8)
        self.assertTrue(all(f["break_even"] == .5 for f in fits))
        self.assertEqual(estimates[-1]["relative_error"], -.5)
        self.assertEqual(estimates[-1]["hits_per_added"], .5)
        self.assertEqual(estimates[-2]["hits_per_added"], "")

    def make_archive(self, root, supported):
        folder = root/t.FOLDER
        folder.mkdir()
        state = "VSTATE 1 0 1 0 231 743 228 2688"
        (root/"probe.log").write_text((state+"\n")*3)
        for phase in ("start","end"):
            model = f"MODEL {t.b.MODEL} {t.KERNEL}"
            lines = [model, model, state, "POOL OK", state]
            if phase == "end":
                lines += [t.b.CHECK, state]
            (folder/(phase+".log")).write_text("\n".join(lines+["DETACHED"]))
        for stage in ("dev","confirm","history"):
            if stage == "history" and not supported:
                break
            tasks = t.prompts(stage)
            old = None
            if stage != "confirm":
                src = "A" if stage=="dev" else "A1"
                old = list(t.b.frames((t.b.PREV/f"board/{src}.log").read_text()))
            for n,p in t.schedule(stage, None if stage=="dev" else 50):
                kernel, _ = t.case(p)
                # The same fast mock rate at 95, 50 and 35 also tests stable
                # selection in the presence of ties and exploratory controls.
                faster = p in (50,35,95) and (stage!="confirm" or supported)
                port = ("fold" if faster else "mix") if p else "plain"
                text = synthetic(tasks[::3-2*n],kernel,port,n,old)
                text = text.replace("DRAFT 1 80",f"DRAFT 1 {p}").replace("fold","mix")
                (folder/f"{stage}-{n}-{p or 'plain'}.log").write_text(text)

    def test_aggregation_and_replay(self):
        for supported in (False,True):
            with self.subTest(supported=supported), TemporaryDirectory() as tmp, redirect_stdout(io.StringIO()):
                root = Path(tmp)
                folder = root/t.FOLDER
                # The temporary IDs are for the synthetic wire only.
                ids = root/"ids.json"
                ids.write_text(json.dumps([[2,5,i] for i in range(8)]))
                with patch.object(t.tasks, "INPUTS", ids):
                    self.make_archive(root, supported)
                    def replay_wire(path, args, commands, live):
                        if "--draft" in args:
                            percent = int(path.stem.rsplit("-",1)[1])
                            self.assertEqual(args[-4:],["--port","mix","--draft",f"1:{percent}"])
                        return path.read_text()
                    # Exercise the live writer using only the synthetic files above.
                    with patch.object(t.four,"run"), patch.object(t.b,"save",replay_wire), \
                         patch.object(Path,"mkdir") as mkdir:
                        actual = t.run(root,True)
                        mkdir.assert_called_once_with(exist_ok=False)
                    data = t.run(root)
                    self.assertEqual(data,actual)
                    self.assertEqual([len(rows) for _,rows in data],[100,48]+([48] if supported else []))
                    self.assertEqual(t.choose(data[0][1]),50)
                    self.assertEqual(t.verdict(data[1][1],50),"supported" if supported else "against")
                    for path, old, new in [
                        ("confirm-2-50.log","DRAFT 1 50","DRAFT 1 80"),
                        ("confirm-2-50.log","PORTS mix","PORTS stock"),
                        ("confirm-2-50.log","3f800000","3f800001"),
                        ("dev-1-50.log","POOL 4","POOL 3"),
                        ("selection.json","1:50","1:35"),
                        ("summary.csv","mix@1:80","mix@1:66"),
                        ("end.log","228 2688","4 832")]:
                        target = folder/path
                        text = target.read_text()
                        self.assertIn(old,text)
                        target.write_text(text.replace(old,new,1))
                        with self.assertRaises(AssertionError,msg=path):
                            t.run(root)
                        target.write_text(text)

    def test_order(self):
        for stage,n in (("dev",5),("confirm",3),("history",2)):
            order = list(t.schedule(stage,None if stage=="dev" else 65))
            self.assertEqual(len(order),2*n)
            self.assertEqual([p for _,p in order[:n]],[p for _,p in order[n:][::-1]])
        with self.assertRaises(AssertionError):
            list(t.schedule("confirm",95))


if __name__ == "__main__":
    unittest.main()

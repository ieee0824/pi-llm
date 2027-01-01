"""Offline checks for paired input measurement, no connection to the NUC."""
from collections import Counter
from contextlib import redirect_stdout
import io
import json
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
from bench_input import counts, order, validate
from report_input import COLUMNS, check, confirm, export, select_development, summary
from report_opencode import check_overlap, sequence, summarize


def trial():
    doc = dict(case="fixture", modes=["4-0","16-63"], steps=["cold"], rounds=2,
               hashes=["sample"], limit=2, rows=[])
    for r in range(3):
        for m in order(doc["modes"], r):
            fast = m == "16-63"
            ident = dict(input_hash="sample", limit=2, predictions="output", eog=False)
            stats = dict(entered=[5]*4, restored=[5]*4, total=160, jobs=30,
                         ticks=[0,50,20,10,30,10,10])
            if not r:
                stats.update(logits="all", routes="routes")
                ident.update(first="raw", logits="all", routes="routes")
            doc["rows"].append(dict(round=r, mode=m, audit=r == 0, identity=ident, stats=stats,
                                    inputs=81, skipped=0, limit=2, step="cold", predictions=2,
                                    first_s=12 if not r else 6 if fast else 8, first_hash="token",
                                    hz=20, tps=1, total_s=14, skip_s=0, free=12,
                                    phase=[100,30,10,160,50,15], emit=[2,0,4,0],
                                    decode=[0,20,5,5,10,5,5,1,1]+([0]*4 if r else [2]*4),
                                    experts=[200 if fast else 800,3200,200],
                                    batch=[0,5,5,6400,25200,11200] if fast else [0,0,80,0,0,0]))
    return doc


class TestInput(unittest.TestCase):
    def test_progress_and_tail(self):
        for width in (4,8,16):
            for n in (1,2,3,16,17,31,32,33,81,471,4363,32768):
                for skip in (0, (n-1)//16*16):
                    groups, writes = counts(n,skip,f"{width}-1")
                    self.assertEqual(sum(k*v for k,v in groups.items()), n-1-skip)
                    self.assertEqual(writes, (skip+63)//64+sum(groups.values()))
                    self.assertEqual(counts(n,skip,f"{width}-0")[1],n-1)
        self.assertEqual(counts(4363,4352,"16-63"), (Counter({8:1,2:1}),70))
        for args in ((65,3,"8-1"), (66,0,"8-192"), (17,0,"32-0"), (16,16,"4-0")):
            with self.assertRaises(ValueError):
                counts(*args)

    def test_counter_validation(self):
        row = trial()["rows"][1]
        validate(row)
        for name, index in (("stats", "restored"), ("batch", 0), ("batch", 2), ("batch", 4),
                            ("batch", 5), ("phase", 4), ("emit", 3), ("decode", 1)):
            bad = trial()["rows"][1]
            if name == "stats":
                bad[name][index][2] -= 1
            else:
                bad[name][index] += 1
            with self.assertRaises(ValueError, msg=name):
                validate(bad)

    def test_audit_outside_timing_and_no_cherry_picking(self):
        data = trial()
        result = summary(data)["results"]["cold"]["16-63"]
        self.assertEqual((result["median_s"], result["change_pct"], result["wins"]), (6,-25,2))
        observed = dict(zip(COLUMNS, result["timed"][0], strict=True))
        self.assertEqual(observed["q8"], 1.5)
        self.assertEqual(observed["outside"], 1)
        self.assertIsNone(observed["guard_max_us"])
        data["rows"].pop()
        with self.assertRaises(ValueError):
            check(data)

    def test_corrupt_score_route_or_order(self):
        for index, field in [(1,"routes"),(1,"first"),(2,"predictions"),(4,"input_hash")]:
            data = trial()
            data["rows"][index]["identity"][field] += "!"
            with self.assertRaises(ValueError):
                check(data)
        data = trial()
        data["rows"].reverse()
        with self.assertRaises(ValueError):
            check(data)

    def test_balanced(self):
        for n in (2,4,10):
            modes = list(range(n))
            for r in (1,3):
                self.assertEqual(order(modes,r), order(modes,r+1)[::-1])
            self.assertEqual(order(modes,3)[0], int(n > 2))

    def test_serialization(self):
        with TemporaryDirectory() as temp:
            folder = Path(temp)
            (folder / "run.json").write_text(json.dumps(trial()))
            with redirect_stdout(io.StringIO()):
                export(folder / "out.json", [folder])
            self.assertEqual(json.loads((folder / "out.json").read_text())["runs"][folder.name],
                             summary(trial()))


class TestDecision(unittest.TestCase):
    def setUp(self):
        self.redirect = redirect_stdout(io.StringIO())
        self.redirect.__enter__()
        self.addCleanup(self.redirect.__exit__, None, None, None)

    @staticmethod
    def screen(case, candidate, other):
        table = {m:dict(timed=[[x] for x in times]) for m, times in (
            ("4-0", [140]*4), ("16-63", [100]*4), ("16-127",candidate), ("16-191",other))}
        return dict(case=case, modes=list(table), results=dict(cold=table))

    def test_pairs_require_median_wins_and_short_case(self):
        short = self.screen("deque", [99]*4, [101]*4)
        medium = self.screen("2025B", [90,90,101,101], [80]*4)
        self.assertEqual(select_development(short,medium), "16-63")
        medium = self.screen("2025B", [96,96,97,101], [80]*4)
        self.assertEqual(select_development(short,medium), "16-127")
        short = self.screen("deque", [99]*4, [97]*4)
        self.assertEqual(select_development(short,medium), "16-191")

    def test_holdout_is_not_a_second_screen(self):
        runs = []
        for name in ("gcd","tickets","sensors"):
            table = {"4-0":dict(timed=[[100]]*4), "16-63":dict(timed=[[92]]*4)}
            runs.append(dict(case=name, modes=list(table), references={"a":{"limit":16}},
                             results=dict(cold=table, repeat=table, follow=table)))
        self.assertEqual(confirm(runs,"16-63"), "16-63")
        with self.assertRaises(ValueError):
            confirm(runs[:2],"16-63")
        runs[-1]["results"]["cold"]["16-63"]["timed"] = [[96]]*4
        with self.assertRaises(ValueError):
            confirm(runs,"16-63")

    def test_opencode_schedule_and_identity(self):
        doc = dict(arms="ABC", rounds=6, case="chat", candidate="16-63", blocks=[])
        for rnd in range(1,7):
            for arm in sequence("ABC",rnd):
                fast = arm != "A"
                row = dict(identity="ids-and-scores",inputs=81,skipped=0,predictions=2,fixed=0,
                           asked=1.,total_s=2.,done_s=3.,proposed=1,accepted=0,
                           first_http_s=1.5,exit=0,requests=1,cli_symbol_s=4.,wall_s=5.)
                doc["blocks"].append(dict(round=rnd,arm=arm,mode="16-63" if fast else "4-0",
                                          overlap=arm == "C",rows=[row],last=[0,5,5] if fast else [0,0,80]))
        data = summarize(doc)["first"]["data"]
        self.assertEqual([len(data[a]["asked"]) for a in "ABC"], [6]*3)
        doc["blocks"][-1]["rows"][0]["identity"] = "changed"
        with self.assertRaises(ValueError):
            summarize(doc)
        doc["blocks"].pop()
        with self.assertRaises(ValueError):
            summarize(doc)

    def test_overlap_requires_two_wins_and_no_slow_tail(self):
        def decisions(first, done):
            data = dict(B=dict(first_http_s=[10.]*6, done_s=[20.]*6),
                        C=dict(first_http_s=[first]*6, done_s=[done]*6))
            return dict(candidate="16-63", rounds=6, arms="ABC",
                        steps=dict(first=dict(data=data), seed=dict(data=data)))
        rows = dict(chat=decisions(9,20),agent=decisions(11,20),sse=decisions(9,21))
        check_overlap(rows)
        rows["sse"] = decisions(9,22)
        with self.assertRaises(ValueError):
            check_overlap(rows)
        rows["sse"] = decisions(10,20)
        with self.assertRaises(ValueError):
            check_overlap(rows)


if __name__ == "__main__":
    unittest.main()

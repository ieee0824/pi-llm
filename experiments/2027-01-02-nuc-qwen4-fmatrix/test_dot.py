"""Offline negative controls for scheduling, exactness and measurement accounting."""
import json
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import unittest

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import plan
import report_dot as report


def artificial(name, trial, mode):
    # No hardware calls. Make candidate 3 2% faster in the target region.
    size, limit, digest = plan.INPUTS[name]
    audit = not trial
    n = limit - 1
    ticks = (1000 - [0, -50, 5, 20, 0][mode]) * n
    dt = ticks / 100000
    stats = dict(ids=[0, 2, 3, 1], work=[3]*4, entered=[5]*4, restored=[5]*4,
                 ticks=[0, ticks+100+4, 0, 0, 0, 0, 0], total=ticks+204)
    if audit:
        stats.update(logits="a"*64, routes="b"*64)
    blocks = n * plan.BLOCKS if mode else 0
    return dict(case=name, audit=audit, variant=mode, round=trial, skipped=0, mode="16-127",
                predictions=limit, eog=False, visible=limit, tps=n/dt, decode_s=dt, total_s=1.1+dt,
                first_s=1., inputs=size, limit=limit, input_hash=digest, top2="5"*64, first="b"*64,
                stats=stats, dot=[0, blocks//2, blocks//2] if mode == 1 else [0, 0, blocks],
                emit=[limit, 0, 3, 0], hz=100000, phase=[200, 100, 10, ticks+204, ticks+104, 12],
                decode=[0, ticks+4] + [0]*11, opt=[ticks//2, ticks - ticks//2, 1, 1, 1, 1, 0, 0])


def series(name):
    return [artificial(name, t, m) for t, m in plan.schedule(name, 3)]


class Checks(unittest.TestCase):
    def test_balanced_development(self):
        rows = series(plan.DEV)
        self.assertEqual(plan.choose(rows), (3, 5, True))
        self.assertEqual({tuple(r["variant"] for r in rows[5+i::5]) for i in plan.MODES},
                         {tuple((j+i) % 5 for j in plan.MODES) for i in plan.MODES})

    def test_mismatch_is_not_a_result(self):
        for key, value in [("first", "e"*64), ("top2", "1"*64), ("eog", True),
                           ("input_hash", "2"*64), ("skipped", 16), ("dot", [0, 0, 1])]:
            rows = series(plan.DEV)
            rows[-1][key] = value
            with self.subTest(key=key), self.assertRaises(ValueError):
                plan.choose(rows)
        for key, value in [("routes", "1"*64), ("logits", "f"*64), ("restored", [5, 5, 4, 5])]:
            rows = series(plan.DEV)
            rows[1]["stats"][key] = value
            with self.subTest(key=key), self.assertRaises(ValueError):
                plan.choose(rows)

    def test_incomplete_or_unbalanced_order(self):
        rows = series("go")
        plan.check_series(rows, "go", 3)
        for bad in (rows[:-1], [rows[1], rows[0]] + rows[2:], rows + rows[:1]):
            with self.assertRaises(ValueError):
                plan.check_series(bad, "go", 3)

    def test_audit_time_does_not_select_winner(self):
        rows = series(plan.DEV)
        rows[1]["hz"] *= 100
        self.assertEqual(plan.choose(rows), (3, 5, True))
        rows = series("routes")
        plan.check_series(rows, "routes", 3)
        result = report.compare(report.adjacent(rows))
        self.assertEqual(result["target_ms"], dict(change_pct=[-2.]*3, wins=2, pairs=2))
        self.assertEqual(result["tps"]["wins"], 2)

    def test_counts_and_timing(self):
        bad = artificial("rust", 0, 1)
        bad["opt"][1] += 1
        with self.assertRaises(ValueError):
            plan.validate(bad)
        row = artificial("rust", 0, 1)
        row["dot"][0] += 1
        with self.assertRaises(ValueError):
            plan.validate(row)
        row = artificial("rust", 0, 1)
        row["stats"]["entered"] = row["stats"]["restored"] = [5]*3
        with self.assertRaises(ValueError):
            plan.validate(row)

    def test_wrong_local_scores(self):
        with TemporaryDirectory() as directory:
            path = Path(directory)
            (path / "samples.json").write_text(json.dumps(series("routes")))
            (path / "first.f32").write_bytes(bytes(4 * 248320))
            with self.assertRaisesRegex(ValueError, "stored first prediction"):
                report.read_case(path)

    def test_weight_instruction_counts(self):
        row = artificial("go", 0, 1)
        # Half of the row-blocks take word products, the other half byte products.
        unit = plan.BLOCKS // 4
        self.assertEqual(report.dot_instructions(row),
                         dict(control=2*unit, word=2*unit, byte=unit, packed=3*unit))
        row["dot"][0] += 1
        row["dot"][1] -= 1
        with self.assertRaises(ValueError):
            report.dot_instructions(row)

    def test_independent_packed_control(self):
        # Both series agree internally. Comparing their controls must still
        # reject a different full-score digest from the later run.
        primary = series("go")
        packed = [artificial("go", t, m) for t, m in plan.schedule("go", 1)]
        for row in packed[:2]:
            row["stats"]["logits"] = "d"*64
        plan.check_series(primary, "go", 3)
        plan.check_series(packed, "go", 1)
        with self.assertRaisesRegex(ValueError, "logit or expert mismatch"):
            plan.compare_identity(primary[0], packed[0])

    def test_saved_measurements(self):
        path = HERE / "board.json"
        d = json.loads(path.read_text())
        result = report.report(d)
        self.assertEqual(result["totals"]["calls"], 56 if result["winner"] == 1 else 82)
        self.assertEqual(result["short"]["target_ms"]["pairs"], 8)
        self.assertEqual(result["packed_short"]["target_ms"]["pairs"], 8)
        d["micro"][1]["dot"][0] -= 1
        with self.assertRaises(ValueError):
            report.report(d)


if __name__ == "__main__":
    unittest.main()

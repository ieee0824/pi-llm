"""Exercise the offline board auditor using synthetic frames in a temporary directory."""
from contextlib import redirect_stdout
import io
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

import board
import check_runs as run


def fixture(folder):
    (folder/"probe.log").write_text("MODEL none scalar\n> POOL OK\n> DETACHED\n")
    sync = run.KERNEL["A"]
    (folder/"load.log").write_text(f"LOADED {run.MODEL}\nKERNEL {sync}\nMODEL {run.MODEL} {sync}\n> DETACHED\n")
    inputs = json.loads((run.HERE/"inputs.json").read_text())
    for trial, order in enumerate(run.ORDER, 1):
        for mode in order:
            k = run.KERNEL[mode]
            lines = ["REUSE 1", "KERNEL "+k, "DRAFT 1 80", f"MODEL {run.MODEL} {k}", f"> MODEL {run.MODEL} {k}"]
            prev = []
            for ids in inputs if trial == 1 else inputs[::-1]:
                reuse = run.preflight.audit.common(prev, ids)
                batches = (len(ids)-reuse+15)//16+1
                calls = 144*batches+2
                rows = run.BODY*batches+151936*2
                unit = calls*64
                pool = {"A": "0 0 0 0 0 0 0",
                        "B": f"3 {unit} {unit} {rows-2*unit} 0 0 {calls}",
                        "C": f"4 {unit} {unit} {rows-3*unit} {unit} {calls} {calls}"}[mode]
                entered = calls*(4 if mode == "C" else 3)
                lines += ["> INPUT "+" ".join(map(str, ids)), f"PREFIX {reuse}",
                          "TOKEN 16 17 3f800000 00000000 31", "TOKEN 151645 17 3f800000 00000000 -", "DONE eos",
                          f"NUC timing inputs={len(ids)} reused={reuse} predictions=2 first_s=1 decode_s=0.5 predictions_per_s=2",
                          "NUC request first_s=1.1 total_s=1.6", f"> STATS 0 0 {calls} 0",
                          f"> AVX2 {entered} {entered} {entered} 0 {rows}", "> POOL "+pool]
                prev = ids
            (folder/f"{mode}{trial}.log").write_text("\n".join([*lines, "> DETACHED", ""]))


class TestAudit(unittest.TestCase):
    def test_both_orders_and_rejection(self):
        with TemporaryDirectory() as temp, redirect_stdout(io.StringIO()):
            folder = Path(temp)
            fixture(folder)
            board.measure(folder)
            path = folder/"C2.log"
            text = path.read_text()
            pool = next(l for l in text.splitlines() if l.startswith("> POOL 4"))
            for old, bad in [("3f800000", "3f800001"), ("TOKEN 16 17", "TOKEN 16 18"),
                             ("00000000 31", "00000000 32"), ("PREFIX 0", "PREFIX 2"),
                             ("1ef377ed", "00000000"), ("DONE eos", "DONE limit"),
                             ("predictions_per_s=2", "predictions_per_s=3"),
                             ("POOL 4", "POOL 3"), (pool, pool.rsplit(" ", 1)[0]+" 0"),
                             (pool, "> POOL 4 64 64 64 0 0 1"), ("STATS 0 0", "STATS 0 1")]:
                self.assertIn(old, text)
                path.write_text(text.replace(old, bad, 1))
                with self.assertRaises(AssertionError, msg=bad):
                    board.measure(folder)
            path.write_text(text)
            (folder/"probe.log").write_text("MODEL none scalar\nERROR pool unsupported\nDETACHED\n")
            with self.assertRaises(AssertionError):
                board.measure(folder)


if __name__ == "__main__":
    unittest.main()

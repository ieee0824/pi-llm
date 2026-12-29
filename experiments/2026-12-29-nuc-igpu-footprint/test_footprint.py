"""In-memory fixtures only: no board, files containing fake timings or signing keys."""
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import footprint as fp
import test_board
import test_probe

HERE = Path(__file__).resolve().parent


def synthetic():
    text = test_board.synthetic().replace("slots=52", "slots=32")
    layout = lambda n: f"chunks={n} bytes={(n-1)*2097152 + n*4096 + 65536}"
    text = text.replace(layout(120), layout(110)).replace("reserved=120", "reserved=110")
    pre, rest = text.split("IGPU QUEUE ")
    post = rest.split("IGPU PRIVATE unchanged=")[1]
    ref = fp.expected()
    first = t = 0xfffff000
    result = []
    for pos in range(4):
        order = range(8) if pos%2 == 0 else reversed(range(8))
        for k in order:
            name = fp.SHADERS[k]
            keys = " ".join(f"{x}={v}" for x, v in ref[pos, name].items())
            t0 = t
            t += [160000, 160000, 160000, 160000, 360000, 400000, 500000, 500000][k]
            result.append(f"IGPU HEAD step={len(result)} pos={pos} shader={name} rows=151936 "
                          f"{keys} begin={t0:016x} stamp={t:016x}")
            t += 32
    t -= 32
    queue = f"IGPU QUEUE ticks={156*(t-first)} start={first:016x} end={t:016x}"
    return pre + queue + "\n" + "\n".join(result) + "\nIGPU PRIVATE unchanged=" + post


class FootprintTests(unittest.TestCase):
    def test_vm(self):
        test_probe.replay((HERE/"vm11.log").read_text(), "vm", full=True)

    def test_timings(self):
        obs, cpu, _, gpu, _ = fp.verify(fp.measure.replay(synthetic(), fp.report))
        self.assertEqual(len(obs), 4)
        for row in obs:
            self.assertAlmostEqual(row["stripe"]*gpu, 500000)
            self.assertAlmostEqual(row["fold16"]*gpu, 160000)
        self.assertEqual(len(cpu), 4)

    def test_wrong_experiment(self):
        for log in [test_board.synthetic(), test_board.synthetic(stripe=True),
                    (fp.HERE.parent/"2026-12-28-nuc-igpu-stripe/board-10-allocation.log").read_text()]:
            with self.assertRaises(ValueError):
                fp.measure.replay(log, fp.report)
        with self.assertRaises(ValueError):
            fp.board.check_programs(b"", False, sweep=True)

    def test_reject_ambiguous_or_changed_result(self):
        text = synthetic()
        for old, new in [
                ("step=31", "step=30"), ("shader=fold16", "shader=stripe"),
                ("rows=151936 ", "rows=151935 "), ("pos=2 shader=fold256", "pos=1 shader=fold256"),
                ("crc=1145132b", "crc=be348dd9"), ("crc=be348dd9", "crc=1145132b"),
                ("step=31 pos=3 shader=fold16", "step=31 pos=3 shader=fold4096"),
                ("bits=416265ce,416265ce", "bits=416265ce,416265cf"),
                ("slots=32", "slots=52"), ("weights=194478080", "weights=388956160"),
                ("reserved=110", "reserved=120"), ("unchanged=1", "unchanged=0"),
                ("submitted=1", "submitted=0"), ("restored=1\n", "restored=0\n"),
                ("start=00000000fffff000", "start=00000000fffff001"),
                ("PONG\n> QUIT\nBYE", "PONG\n> QUIT"),
                ("begin=00000000fffff000", "begin=00000000ffffefff")]:
            with self.subTest(field=old):
                self.assertIn(old, text)
                with self.assertRaises(ValueError):
                    fp.measure.replay(text.replace(old, new, 1), fp.report)


if __name__ == "__main__":
    unittest.main()

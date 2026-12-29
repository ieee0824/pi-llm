"""Offline only. Keep mock timing data in memory, separate from hardware logs."""
from functools import partial
from pathlib import Path
import unittest
import board
from board import measure, vocab
import test_probe

HERE = Path(__file__).resolve().parent
SPEED = (HERE.parent/"2026-12-28-nuc-igpu-speed"/"board-8.log").read_text()


def synthetic(stripe=False):
    """Keep the transport proof. Substitute a 28- or 32-walker test schedule."""
    cpu = ["IGPU CPU restored=2800 rows=759680,759680,759680,759680 verified=607744"]
    for rnd in range(4):
        cpu.append(f"IGPU BATCH round={rnd} cpu4=14000000,15000000,17000000,19000000 "
                   "verified=1519360")
    old = SPEED.split("IGPU CPU ")[1].splitlines()[0]
    text = SPEED.replace("IGPU CPU "+old, "\n".join(cpu)).replace(
        "chunks=114 bytes=237510656", f"chunks=120 bytes={119*2097152+120*4096+65536}"
    ).replace("slots=40", "slots=52").replace("reserved=114", "reserved=120")
    if stripe:
        text = text.replace("chunks=120 bytes="+str(119*2097152+120*4096+65536),
                            "chunks=215 bytes="+str(214*2097152+215*4096+65536))
        text = text.replace("weights=194478080", "weights=388956160").replace(
            "slots=52", "slots=56").replace("reserved=120", "reserved=215")
    first = 0xfffff000
    t, index = first, 0
    lines = []
    ref = vocab.expected()
    for rnd in range(4):
        order = range(8 if stripe else 7)
        for trial in (order if rnd % 2 == 0 else reversed(order)):
            width = 1 if trial == 7 else max(1, trial-2)
            shader = "stripe" if trial == 7 else f"batch{width}" if width > 1 else "solo"
            before = t
            t += 400000 if trial == 7 else (500000, 720000, 890000, 1100000)[width-1]
            positions = [rnd] if trial == 7 else [trial] if width == 1 else range(width)
            for pos in positions:
                a, b, x, y = ref[pos]
                lines.append(f"IGPU HEAD step={index} pos={pos} shader={shader} rows=151936 "
                             f"crc={vocab.CRCS[pos]} top={a} second={b} bits={x:08x},{y:08x} "
                             f"begin={before:016x} stamp={t:016x}")
                index += 1
            t += 32
    t -= 32
    queue = f"IGPU QUEUE ticks={156*(t-first)} start={first:016x} end={t:016x}"
    return (text.split("IGPU QUEUE ")[0] + queue + "\n" + "\n".join(lines)
            + "\nIGPU PRIVATE unchanged=" + text.split("IGPU PRIVATE unchanged=")[1])


class ReuseTests(unittest.TestCase):
    def test_vm(self):
        test_probe.replay((HERE/"vm9.log").read_text(), "vm", full=True)

    def test_schedule(self):
        rows = measure.replay(synthetic(), board.report)
        obs, _, gpu, _ = board.verify(rows)
        self.assertEqual(len(obs), 4)
        for n, ticks in [(2, 720000), (3, 890000), (4, 1100000)]:
            old, new, cpu, faster = board.comparison(obs, n)
            self.assertTrue(faster)
            self.assertEqual(len(cpu), 3)
            self.assertAlmostEqual(old[0]*gpu, n*500000)
            self.assertAlmostEqual(new[0]*gpu, ticks)

    def test_stripe_schedule(self):
        text = synthetic(stripe=True)
        report = partial(board.report, stripe=True)
        rows = measure.replay(text, report)
        obs, _, gpu, _ = board.verify(rows, stripe=True)
        old, new, _, shorter = board.comparison(obs, 1)
        self.assertTrue(shorter)
        self.assertAlmostEqual(old[1]*gpu, 500000)
        self.assertAlmostEqual(new[1]*gpu, 400000)
        with self.assertRaises(ValueError):
            measure.replay(text, board.report)
        with self.assertRaises(ValueError):
            measure.replay(synthetic(), report)
        for a, b in [("pos=2 shader=stripe", "pos=0 shader=stripe"),
                     ("shader=stripe", "shader=solo"),
                     ("weights=388956160", "weights=194478080"),
                     ("reserved=215", "reserved=120")]:
            with self.subTest(field=a):
                self.assertIn(a, text)
                with self.assertRaises(ValueError):
                    measure.replay(text.replace(a, b, 1), report)
        # Vary the other three positions. Only the position corresponding
        # to the round is the control for that striped dispatch.
        for i, (_, solo, _) in enumerate(obs):
            for j in range(4):
                if j != i:
                    solo[j] *= .5
        self.assertEqual(board.comparison(obs, 1)[0], old)

    def test_threshold(self):
        def decision(durations):
            obs = [([1]*4, [5]*4, {2: ms}) for ms in durations]
            return board.comparison(obs, 2)[-1]
        self.assertTrue(decision((100, 9, 8, 9)))
        self.assertFalse(decision((1, 9.1, 8, 9.1)))
        self.assertFalse(decision((1, 8, 8, 10)))

    def test_wrong_log(self):
        with self.assertRaises(ValueError):
            measure.replay(SPEED, board.report)
        with self.assertRaises(ValueError):
            measure.replay(synthetic())

    def test_corruption(self):
        text = synthetic()
        second = next(s for s in text.splitlines() if "step=5 pos=1 " in s)
        for a, b in [
            ("slots=52", "slots=51"), ("reserved=120", "reserved=114"),
            ("unchanged=1", "unchanged=0"), ("rows=759680", "rows=759679"),
            ("verified=1519360", "verified=1519359"),
            ("round=2", "round=0"), ("cpu4=14000000", "cpu4=0"),
            ("crc=be348dd9", "crc=be348dd8"), ("top=2374", "top=2373"),
            ("step=13 pos=0 shader=batch4", "step=13 pos=0 shader=solo"),
            ("step=51 ", "step=52 "), ("rows=151936 ", "rows=0 "),
            (second, second[:-2]+"ff"), (second+"\n", ""),
            ("start=00000000fffff000", "start=00000000fffff001"),
            ("IGPU QUEUE ticks=", "IGPU QUEUE ticks=8"),
            ("IGPU OK head", "IGPU MISMATCH step=51\nIGPU OK head"),
            ("restored=1\n", "restored=0\n"), ("BYE\n", ""),
        ]:
            with self.subTest(field=a):
                self.assertIn(a, text)
                with self.assertRaises(ValueError):
                    measure.replay(text.replace(a, b, 1), board.report)


if __name__ == "__main__":
    unittest.main()

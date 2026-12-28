"""Offline checks of the actual LAN transcripts, without using a GPU."""
import contextlib
import io
from pathlib import Path
import unittest
import probe

HERE = Path(__file__).resolve().parent


class Replay(io.BytesIO):
    def __init__(self, text, sample):
        super().__init__(text.encode("ascii"))
        self.sample = sample
        self.uploaded = False

    def settimeout(self, timeout):
        pass

    def makefile(self, mode):
        return contextlib.nullcontext(self)

    def sendall(self, request):
        if self.sample is not None and self.sample == request and not self.uploaded:
            self.uploaded = True
            return
        probe.check(self.readline() == b"> " + request, "unexpected request", request[:32])


def replay(text, mode, sample=None, full=False):
    conn = Replay(text, sample)
    log = io.StringIO()
    with contextlib.redirect_stdout(io.StringIO()):
        probe.run(conn, log, mode, mode == "vm", mode == "vm", mode == "vm", sample, full)
    probe.check(conn.read() == b"" and text == log.getvalue(), "trailing or missing data")
    probe.check(conn.uploaded == (sample is not None), "tile transfer")


class ProbeTests(unittest.TestCase):
    def test_wake_and_one_shot(self):
        replay((HERE/"board-2-wake.log").read_text(), "wake")
        replay((HERE/"board-4-screen.log").read_text(), "screen")

    def test_no_free_window(self):
        text = (HERE/"board-3-map.log").read_text()
        self.assertIn("IGPU GGTT witness=1 scans=5 occupied=5 sq=0000\n", text)
        self.assertTrue(text.endswith("IGPU STOP no-empty-window\nDONE igpu\n"))
        self.assertNotIn("IGPU IMAGE", text)

    def test_failed_shader(self):
        text = (HERE/"board-5-simd.log").read_text()
        with self.assertRaisesRegex(ValueError, "arithmetic-mismatch"):
            replay(text, "simd")
        observed = text.split("IGPU SIMD values=")[1].splitlines()[0]
        delta = [int(a)-b for a, b in zip(observed.split(","), probe.simd_expected(), strict=True)]
        self.assertEqual(delta, ([0]*4 + [123200]*4)*2)
        self.assertEqual(text.count("IGPU DISPLAY words=98304 restored=1"), 4)

    def test_bad_proofs(self):
        text = (HERE/"board-4-screen.log").read_text()
        for old, new in [
            ("restored=1", "restored=0"),
            ("IGPU OK strip", "IGPU STOP busy"),
            ("fault=00000000", "fault=00000001"),
            ("head=00001980", "head=00000000"),
            ("pinned=0", "pinned=1"),
            ("IGPU RESULT values=524288", "IGPU RESULT values=524287"),
            ("BYE", "ERROR"),
        ]:
            self.assertIn(old, text)
            with self.subTest(old=old), self.assertRaises(ValueError):
                replay(text.replace(old, new, 1), "screen")

    def test_full_tile_log(self):
        import tile
        text = (HERE / "board-6-project.log").read_text()
        # Public transcript fixture. The full-precision oracle is reconstructed
        # only when the original private sample is available.
        oracle = (HERE / "tile-host.log").read_text().splitlines()
        self.assertIn("IGPU TILE dots=1024 terms=1024 scores=16 " +
                      oracle[-2].replace("_crc32=", "_crc="), text)
        self.assertIn("IGPU SCORES bits=" + oracle[-1].split("=")[-1], text)
        self.assertIn(f"SEND tile {tile.SIZE}\n", text)
        self.assertTrue(text.endswith("IGPU OK project\nDONE igpu\n> PING\nPONG\n> QUIT\nBYE\n"))
        self.assertEqual(text.count("IGPU DISPLAY words=98304 restored=1"), 4)
        path = tile.ROOT / "build/nuc/igpu-uefi/tile.bin"
        if path.is_file():
            raw = path.read_bytes()
            replay(text, "project", raw)
            for old, new in [("dots=1024", "dots=1023"), ("c099439b", "c099439a"),
                             ("SEND tile 28672", "SEND tile 1000")]:
                self.assertIn(old, text)
                with self.subTest(old=old), self.assertRaises(ValueError):
                    replay(text.replace(old, new), "project", raw)

    def test_real_head_and_restore(self):
        # Replay the already recorded protocol only. No model weights are
        # needed to validate the receiver's counts, clocks and CPU/GPU rows.
        import vocab

        class Payload:
            def __len__(self):
                return vocab.SIZE

        transcript = (HERE/"board-7-head.log").read_text()
        replay(transcript, "head", Payload())
        for old, new in [("SEND head 194510848", "SEND head 1"),
                         ("fault=00000000", "fault=00000001"),
                         ("restored=1", "restored=0"),
                         ("crc=c52b0bab", "crc=c52b0baa")]:
            self.assertIn(old, transcript)
            with self.subTest(old=old), self.assertRaises(ValueError):
                replay(transcript.replace(old, new, 1), "head", Payload())

    def test_foreign(self):
        replay((HERE/"vm6.log").read_text(), "vm")
        replay((HERE/"vm7.log").read_text(), "vm", full=True)



class VocabTests(unittest.TestCase):
    def data(self):
        # Synthetic clocks for parser tests only. Never used as hardware logs.
        import vocab
        rows = [
            "IGPU CLOCK us=20000 tsc=40000000,40000000,40000000",
            "IGPU CPU restored=7 rows=151936,151936,151936,151936 verified=607744",
            f"IGPU PRIVATE chunks=98 bytes={97*2097152+98*4096+65536} weights=194478080 inputs=65536 slots=8",
            "IGPU PRIVATE unchanged=1 reserved=98 until=poweroff",
        ]
        for i in range(3):
            rows.append(f"IGPU CAL sample={i} tsc=10000000 gpu=100000")
        trace = vocab.expected()
        keys = [f"pos={i} top={a} second={b} bits={x:08x},{y:08x}" for i,(a,b,x,y) in enumerate(trace)]
        for key in keys:
            rows.append(f"IGPU BASE {key} single=50000000 pool4=20000000")
        start = (1<<32)-10000
        t = start
        for step,slot in enumerate(vocab.ORDER):
            shader = "byte" if slot%2 else "word"
            t = (t+(100000 if slot%2 else 200000)) & 0xffffffff
            rows.append(f"IGPU HEAD step={step} {keys[slot//2]} shader={shader} rows={vocab.ROWS} "
                        f"crc={vocab.CRCS[slot//2]} stamp={t:016x}")
        rows.append(f"IGPU QUEUE ticks=120200000 start={start:016x} end={t:016x}")
        return rows

    def test_timestamps_include_wrap(self):
        import vocab
        times, tsc, gpu, elapsed = vocab.verify(self.data())
        self.assertEqual((tsc,gpu,elapsed), (2000000,20000,60.1))
        self.assertEqual(times[1:], [dict(single=25,pool4=10,word=10,byte=5)] * 3)

    def test_reject_incomplete_wrong_cpu_and_clock(self):
        import vocab
        source = "\n".join(self.data())
        for old,new in [("verified=607744","verified=1"), ("unchanged=1","unchanged=0"),
                        ("gpu=100000", "gpu=500000"), ("ticks=120200000", "ticks=2000000"),
                        ("rows=151936 crc=", "rows=151935 crc="), ("pos=0 top=2374", "pos=0 top=42"),
                        ("crc=be348dd9", "crc=be348dd8"), ("shader=word", "shader=byte")]:
            self.assertIn(old, source)
            with self.subTest(old=old), self.assertRaises(ValueError):
                vocab.verify(source.replace(old, new, 1).splitlines())


if __name__ == "__main__":
    unittest.main()

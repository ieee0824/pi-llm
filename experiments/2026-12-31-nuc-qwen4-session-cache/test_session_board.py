"""Offline session-bench checks. No weights, sockets or tokenizer required."""
from contextlib import nullcontext, redirect_stdout
import hashlib
import io
import json
from pathlib import Path
import struct
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import board


class Guest:
    def __init__(self):
        self.mode = None
        self.fixed = False
        self.armed = False
        self.last = None
        self.header_skip = 0
        self.runs = []
        self.scores = struct.pack("<ff", 2, 1) + bytes(4 * (248320 - 2))

    def hello(self):
        return board.COUNT, board.STATE, 1

    def state(self, expected):
        assert expected == board.STATE

    def status(self):
        return board.COUNT, 1, 1

    def limits(self):
        return 32768, 1024

    def session_supported(self):
        return True

    def clear_session(self):
        self.last = None
        return True

    def memory(self, count):
        assert count == board.COUNT
        return dict(runtime=True, free_bytes=(10 << 30) - (board.SESSION_BYTES if self.last else 0))

    def ask(self, cmd, expected=None):
        if cmd.startswith("Q4 MODE "):
            self.mode = cmd
            reply = cmd
        elif cmd == "Q4 MODE":
            reply = self.mode
        elif cmd.startswith("Q4 PREFIX"):
            if cmd.endswith("CLEAR"):
                self.fixed = self.armed = False
                self.header_skip = 0
            elif cmd.endswith("ON"):
                self.fixed = True
            reply = f"Q4 PREFIX {int(self.fixed)} {int(self.armed)} {self.header_skip} {66813952 if self.armed else 0}"
        elif cmd.startswith("Q4 PREFILL"):
            reply = "Q4 PREFILL mix4 " + ("0 0" if cmd.endswith("mix4") else self.groups)
        elif cmd == "Q4 LAST":
            reply = (f"Q4 LAST {board.PLAN} 4 ids=[0,2,3,1] jobs=2 work=[1,1,1,1] "
                     "entered=[1,1,1,1] restored=[1,1,1,1] ticks=[0,1,1,1,1,1,1] total=10")
            if self.mode.endswith(" 1"):
                reply += f" logits={hashlib.sha256(self.scores).hexdigest()} routes=" + "c" * 64
        else:
            raise AssertionError(cmd)
        assert expected is None or reply == expected
        return reply

    def decode(self, ids, limit, scores, *, session):
        assert scores == self.mode.endswith(" 1")
        result = dict(tokens=[(0, 1, "40000000", "3f800000")] * limit, input=ids, limit=limit,
                      eog=False, calls=4, total_s=limit + .5, ask_s=100., done_s=101. + limit,
                      received_s=[float(n+1) for n in range(limit)])
        self.header_skip = 16 if self.armed else 0
        self.armed = self.fixed
        skip = self.header_skip
        if session:
            scope, end, slots = session
            assert end == len(ids) - 7
            before, bounds = (self.last[1:] if self.last and self.last[0] == scope else ([], []))
            lcp = board.common(ids, before)
            skip = max((p for p in bounds if p <= lcp), default=0)
            pt = (end - 1) // 16 * 16
            points = [pt, pt - 16][:slots]
            self.last = scope, ids, points
            result["session"] = dict(lcp=lcp, skipped=skip, points=points, bytes=slots * board.SESSION_BYTES)
        self.groups = f"{(len(ids)-1-skip)%4//2} {(len(ids)-1-skip)//4}"
        self.runs.append(skip)
        return result, (self.scores if scores else b"")


class BoardTests(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.out = Path(folder.name)
        self.guest = Guest()
        prompt = dict(seed=([3]*89 + board.SUFFIX, 1), follow=([3]*121 + board.SUFFIX, 4))
        self.enterContext(patch.object(board, "prompts", return_value=prompt))
        self.enterContext(patch.object(board, "client", return_value=nullcontext(self.guest)))
        self.enterContext(patch.object(board.terminal, "configure", return_value=(2, board.METHOD)))
        self.enterContext(redirect_stdout(io.StringIO()))

    def test_smoke(self):
        board.run(self.out, "smoke", "smoke", None, 1, False)
        self.assertEqual(self.guest.runs, [
            0, 0, 0,
            0, 0, 0, 80, 112, 0, 0, 80,
            0, 64, 64, 80, 112, 0, 0, 80,
            0, 16,
        ])
        self.assertIsNone(self.guest.last)
        self.assertEqual(self.guest.mode, f"Q4 MODE {board.PLAN} 4 0")

    def test_timing_resume(self):
        with self.assertRaises(ValueError):
            board.run(self.out, "timing", "jp", 1, 1, False)
        board.run(self.out, "parity", "jp", 1, 1, False)
        self.assertEqual(self.guest.runs, [0, 0, 0, 80])
        self.guest.runs.clear()
        board.run(self.out, "timing", "jp", 1, 1, False)
        self.assertEqual(self.guest.runs, [0, 0, 0, 80])
        self.assertIsNone(board.summary(self.out, "jp")["timing_pass"])
        board.run(self.out, "timing", "jp", 1, 4, False)
        self.assertEqual(self.guest.runs, [0, 0, 0, 80] + [0, 80, 0, 0]*2 + [0, 0, 0, 80])
        data = board.summary(self.out, "jp")
        self.assertEqual(data["pairs"], 4)
        self.assertFalse(data["timing_pass"])
        self.assertIsNone(data["visible_400_within_60s"])
        with self.assertRaises(ValueError):
            board.run(self.out, "parity", "tool", 2, 1, False)

    def test_audit_mismatch_stops(self):
        board.run(self.out, "parity", "jp", 1, 1, False)
        path = self.out / "jp-seed.ref.json"
        data = json.loads(path.read_text())
        data["routes"] = "d" * 64
        board.save(path, data)
        with self.assertRaisesRegex(ValueError, "routes"):
            board.run_arm(self.guest, self.out, "jp", board.Arm("extra", 1, True), self.out / "extra.json")
        self.assertTrue((self.out / "extra.partial").exists())
        self.assertFalse((self.out / "extra.json").exists())


if __name__ == "__main__":
    unittest.main()

"""Synthetic checks only. Run with python3 -B test_runner.py on macOS."""

import os
import tempfile
import unittest
from unittest.mock import patch

import runner


class RunnerTests(unittest.TestCase):
    def test_submission(self):
        source = """import math, heapq, statistics, collections, functools, itertools, sys
print(sys.stdin.buffer.readline().decode().strip(), math.isqrt(25), len(sys.stdin.buffer.read()))
exit()
"""
        data = "日本語\n".encode() + b"x" * 200000
        result, out, elapsed = runner.run(source, data)
        self.assertEqual((result, out), ("OK", "日本語 5 200000\n".encode()))
        self.assertGreater(elapsed, 0)

    def test_early_exit(self):
        data = b"x" * 524288
        for _ in range(3):
            self.assertEqual(runner.run("", data)[:2], ("OK", b""))
            self.assertEqual(runner.run("print('ok')", data)[:2], ("OK", b"ok\n"))
            self.assertEqual(runner.run("if:", data)[:2], ("CE", b""))

    def test_failures(self):
        for source, verdict in (("def :", "CE"), ("1/0", "RE"), ("while True: pass", "TLE"),
                                ("import os; os.close(1); os.close(2)\nwhile True: pass", "TLE")):
            with self.subTest(source=source):
                self.assertEqual(runner.run(source, b"", seconds=0.3)[0], verdict)

    def test_limits(self):
        with patch.object(runner, "OUTPUT_LIMIT", 65536):
            for fd in (1, 2):
                code = f"import os; os.write({fd}, b'x' * 100000)"
                self.assertEqual(runner.run(code, b"")[0], "OLE")
        with patch.object(runner, "MEMORY_LIMIT", 48 * 1024**2):
            code = "import time; a = bytearray(64 * 1024**2); time.sleep(0.5)"
            self.assertEqual(runner.run(code, b"")[0], "RE")

    def test_boundaries(self):
        with tempfile.NamedTemporaryFile() as fixture, patch.dict(os.environ, {"TEST_FAKE": "123"}):
            source = f"""
import os, socket, subprocess
assert 'TEST_FAKE' not in os.environ
for operation in [
    lambda: open({fixture.name!r}, 'rb'),
    lambda: open('probe.txt', 'x'),
    lambda: socket.socket().bind(('127.0.0.1', 0)),
    lambda: os.kill(os.getppid(), 0),
]:
    try:
        operation()
    except PermissionError:
        continue
    raise AssertionError
try:
    subprocess.run(['/usr/bin/true'])
except (PermissionError, BlockingIOError):
    pass
else:
    raise AssertionError
print('denied')
"""
            self.assertEqual(runner.run(source, b"")[:2], ("OK", b"denied\n"))

    def test_setup_error(self):
        with patch.object(runner, "_CHILD", "raise RuntimeError('test setup failure')"):
            with self.assertRaisesRegex(RuntimeError, "test setup failure"):
                runner.run("pass", b"")


if __name__ == "__main__":
    unittest.main()

"""Offline predecessor checks. No connection, keys or model needed."""
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import switch32
from test_switch import Wire, replies
from channel import Channel


def legacy():
    return replies(True, False)[:-2] + [
        "Q4 LIMITS 32768 1024", "Q4 SMP 2",
        *("Q4 " + name + " 1" for name in
          "Q8 JOINT BLOCK4 EXPERT MIXER DECODE STREAM DENSE LINE STRIDE EMIT".split()),
        "ERROR Q4 command", "BYE",
    ]


class Switch32(unittest.TestCase):
    def test_from_32k_only(self):
        sock = Wire(None, legacy())
        with switch32.closing(Channel(sock)) as q:
            switch32.leave_old(q, False)
        self.assertEqual(sock.sent[-1], b"QUIT\n")
        self.assertEqual(sock.sent.count(b"QUIT\n"), 1)

    def test_no_quit_on_other_guests(self):
        for old, other in [("Q4 LIMITS 32768 1024", "Q4 LIMITS 4096 1024"),
                           ("ERROR Q4 command", "Q4 SESSION 1 2"),
                           ("Q4 SMP 2", "Q4 SMP 1"),
                           ("Q4 EMIT 1", "ERROR Q4 command")]:
            lines = legacy()
            lines[lines.index(old)] = other
            sock = Wire(None, lines)
            with self.subTest(old=old), switch32.closing(Channel(sock)) as q:
                with self.assertRaises(ValueError):
                    switch32.leave_old(q, False)
                self.assertNotIn(b"QUIT\n", sock.sent)


if __name__ == "__main__":
    unittest.main()

"""Script the dedicated launcher's TCP sessions without touching a real board."""
import io
from pathlib import Path
import sys
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import channel
import terminal
from test_channel import Fake, token


STATUS = f"Q4 STATUS 1 1 {channel.COUNT} {channel.COUNT} {channel.TOTAL} {channel.TOTAL} 1 0"
HELLO = ("READY pillm-nuc/1", "PONG", "RAM 1", channel.STATE, STATUS,
         "Q4 CHECK 80 1", channel.STATE, STATUS)
PROBE = ("PONG", channel.STATE, STATUS)


class Socket(Fake):
    def __enter__(self):
        self.timeouts = []
        return self

    def __exit__(self, *exc):
        self.f.close()

    def setsockopt(self, *args):
        pass

    def settimeout(self, value):
        self.timeouts.append(value)

    def gettimeout(self):
        return self.timeouts[-1]


class OpenCodeLinkTests(unittest.TestCase):
    def setUp(self):
        sock = self.enterContext(patch.object(channel.socket, "socket"))
        self.accept = sock.return_value.__enter__.return_value.accept

    def serve(self, *sockets):
        self.accept.side_effect = [(s, (channel.PEER, 49152)) for s in sockets]

    def test_start_generate_clear_and_detach_once(self):
        s = Socket(*HELLO, *PROBE, "ERROR Q4 command", "Q4 START 1 1", token(0, 0),
                   "Q4 END 1 0 4", "Q4 DONE", channel.STATE, *PROBE, "Q4 SESSION 1 2",
                   "Q4 SESSION CLEARED", channel.STATE, STATUS, "DETACHED")
        self.serve(s)
        with terminal.OpenCodeLink() as link:
            with link.connection() as (_, meta):
                self.assertEqual(meta, (channel.COUNT, channel.STATE, 1))
            out = []
            terminal.generate([3], 1, [b"ok"], out.append, timeout=7, link=link)
            self.assertEqual(out, ["ok", ""])
            self.assertTrue(terminal.clear_session(link=link))
            self.assertNotIn(b"DETACH\n", s.sent)
        self.assertEqual(s.sent[-1], b"DETACH\n")
        self.assertEqual(s.sent.count(b"Q4 CHECK\n"), 1)
        self.assertEqual(s.sent.count(b"PING\n"), 3)
        self.assertEqual(s.timeouts, [180, 7, 180, 10, 180, 10])
        self.assertTrue(s.f.closed)
        self.accept.assert_called_once()

    def test_idle_disconnect_can_reconnect_before_ask(self):
        first, second = Socket(*HELLO), Socket(*HELLO, "DETACHED")
        self.serve(first, second)
        with terminal.OpenCodeLink() as link:
            with link.connection() as (q, _):
                self.assertIs(q.sock, first)
            with link.connection() as (q, _):
                self.assertIs(q.sock, second)
                self.assertTrue(first.f.closed)
        self.assertEqual(first.sent[-1], b"PING\n")
        self.assertEqual(second.sent[-1], b"DETACH\n")
        self.assertEqual(self.accept.call_count, 2)

    def test_no_retry_on_eof_after_ask(self):
        s = Socket(*HELLO, "ERROR Q4 command")
        self.serve(s)
        with terminal.OpenCodeLink() as link:
            with self.assertRaises(EOFError):
                terminal.generate([3], 1, [b"ok"], print, link=link)
            self.assertTrue(s.f.closed)
        self.accept.assert_called_once()
        self.assertEqual(s.sent[-1], b"Q4 ASK 1 0 3\n")

    def test_idle_disconnect_on_final_detach_does_not_reconnect(self):
        s = Socket(*HELLO)
        self.serve(s)
        with terminal.OpenCodeLink() as link:
            with link.connection():
                pass
        self.assertEqual(s.sent[-1], b"DETACH\n")
        self.assertTrue(s.f.closed)
        self.accept.assert_called_once()

    def test_invalid_idle_receipt_does_not_reconnect(self):
        for bad in (("wrong",), ("PONG", "VSTATE 0"), ("PONG", channel.STATE, STATUS[:-3]+"0 0")):
            with self.subTest(response=bad):
                s = Socket(*HELLO, *bad)
                self.serve(s)
                self.accept.reset_mock()
                with terminal.OpenCodeLink() as link:
                    with link.connection():
                        pass
                    with self.assertRaises(ValueError), link.connection():
                        self.fail("invalid connection handed to caller")
                self.assertTrue(s.f.closed)
                self.assertNotIn(b"DETACH\n", s.sent)
                self.accept.assert_called_once()

    def test_private_lifetime_and_no_wire_log(self):
        s = Socket(*HELLO, "DETACHED")
        self.serve(s)
        with terminal.OpenCodeLink() as link:
            with self.assertRaises(ValueError):
                terminal.generate([3], 1, [b"ok"], print, link=link, log=io.StringIO())
            self.accept.assert_not_called()
            with link.connection():
                with self.assertRaises(ValueError), link.connection():
                    self.fail("nested lease")
        with self.assertRaises(ValueError), link.connection():
            self.fail("closed lease")
        self.accept.assert_called_once()


if __name__ == "__main__":
    unittest.main()

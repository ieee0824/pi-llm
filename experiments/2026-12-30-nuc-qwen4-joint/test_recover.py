"""Replay the two working handshakes and check refusal paths without a LAN."""
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock, patch
import io

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import recover as r
from analyze import Replay
from test_switch import Wire

LOGS = HERE / "results"


class RecoverTests(unittest.TestCase):
    def lines(self, log):
        return (LOGS / (log + ".log")).read_text().splitlines()

    def transcript(self, lines):
        q = Replay.__new__(Replay)
        q.lines = iter(lines)
        return q

    def test_actual_control_and_transition(self):
        r.prerequisite(self.lines("board"), False)
        control = self.lines("control-recovery")
        r.prerequisite(control, True)
        q = self.transcript(control[3:-1])
        r.verify_empty(q, False)
        self.assertIsNone(next(q.lines, None))
        handoff = self.lines("empty-control")
        first = handoff.index("EFI offer 1")
        for lines, joint in ((handoff[1:first], False), (handoff[first+2:-1], True)):
            q = self.transcript(lines)
            r.verify_empty(q, joint, leaving=not joint)
            self.assertIsNone(next(q.lines, None))

    def test_only_empty_h_can_get_quit(self):
        source = self.lines("empty-control")
        end = source.index("EFI offer 1")
        for match, replacement in (
                ("Q4 STATUS 1 1 0 491 0 32897838496 1 0", "Q4 STATUS 1 1 491 491 32897838496 32897838496 1 0"),
                ("Q4 PREFIX 0 0 0 0", "Q4 PREFIX 1 1 0 66813952"),
                ("ERROR Q4 command", "Q4 JOINT 1"),
                (r.channel.STATE, "VSTATE 1 0 1 0 1 543 4 832")):
            lines = [replacement if line == match else line
                     for line in source[1:end] if not line.startswith("> ")]
            conn = Wire(r.channel.ADDRESS, lines)
            q = r.channel.Channel(conn)
            with self.assertRaises(ValueError):
                r.verify_empty(q, False, leaving=True)
            q.close()
            self.assertNotIn(b"QUIT\n", conn.sent)

    def test_proof_and_image_limits(self):
        for lines, empty in (([], True), ([], False), (self.lines("board"), True),
                             (self.lines("board")[:-1], False),
                             (self.lines("control-recovery")[:-1], True)):
            with self.assertRaises(ValueError):
                r.prerequisite(lines, empty)
        with self.assertRaises(ValueError):
            r.run(None, None, None, b"wrong", None, from_empty=False)

    def test_single_offer_and_no_quit_when_waiting_for_the_launcher(self):
        boot, app = Mock(), Mock()
        boot.getsockname.return_value = r.serve.HOST
        app.getsockname.return_value = r.channel.ADDRESS
        boot.accept.return_value = Wire(r.serve.HOST, []), (r.channel.PEER, 12345)
        blob = b"Q4 PREFIX v1 Q4 PREFILL v1 Q4 Q8 1 Q4 PHASE Q4 JOINT 1 Q4 JOINT LAST "
        with patch.object(r, "J", r.hashlib.sha256(blob).hexdigest()), \
                patch.object(r, "waiting", side_effect=[boot, boot]), \
                patch.object(r.serve, "transfer") as transfer:
            with self.assertRaisesRegex(ValueError, "launcher returned"):
                r.run(boot, app, None, blob, io.StringIO(), from_empty=False)
            transfer.assert_called_once()
        app.accept.assert_not_called()


if __name__ == "__main__":
    unittest.main()

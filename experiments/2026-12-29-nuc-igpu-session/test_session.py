"""In-memory protocol fixtures. No fabricated measurements are saved."""
import re
import contextlib
import io
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch, Mock

sys.path.insert(0, str(Path(__file__).resolve().parent))
import session as lab
import check_resume
import compare
import control
import first_stop
import standby

PREAMBLE = "READY pillm-nuc/1\n> PING\nPONG\n> CAPS\nRAM 1\n"
RAW = (lab.board.HERE/"board-9.log").read_text()
SETUP, RESULT = RAW.removeprefix(PREAMBLE).split("SEND head 194510848\n")
RESULT, _ = RESULT.split("IGPU OK head\n")


def status(i):
    return f"> IGPU SESSION\nSESSION id={i} max=24 ready={int(i>0)}\n"


def mock_connection(start, presets, finish=False):
    i = start
    lines = PREAMBLE + status(i)
    for name in presets:
        i += 1
        lines += (SETUP+"SEND head 194510848\n" if i == 1 else f"> IGPU NEXT {i} {name}\n")
        # Shift the common time base only. These check protocol acceptance,
        # never hardware timing. Include a wrapped CSB at submission four.
        chunk = re.sub(r"(?<==)[a-f0-9]{16}\b", lambda m: f"{int(m[0],16)+(i-1)*2**32:016x}", RESULT)
        chunk = chunk.replace("pages=384", f"pages={96*(3+i)}")
        chunk = chunk.replace("csb=00001001", f"csb={(2*i-1)%12*0x1001:08x}")
        if i > 1:
            before = ("IGPU PRIOR tail=00000000 head=00000000 start=00000000 ctl=00000000 "
                      "hws=00000000 mi=00000200 status=00018001 high=00000000 mode=00000000 "
                      f"csb={(2*i-3)%12*0x1001:08x} head2=00000000 ccid=00000000\n")
            chunk = chunk.replace(lab.probe.ACK+"\n", lab.probe.ACK+"\n"+before)
        lines += (chunk + f"IGPU SESSION id={i} limit={lab.LIMITS[name]} reused={int(i>1)} "
                  "max=24 els_hi=00000000\nIGPU OK head\nDONE igpu\n" + status(i))
    return lines + "> PING\nPONG\n" + ("> QUIT\nBYE\n" if finish else "> IGPU DETACH\nDETACHED\n")


class SessionTests(unittest.TestCase):
    def test_mac_controls_are_bounded(self):
        status = control.parse([])
        self.assertTrue(status.attach and not status.boot and not status.finish and not status.limits)
        self.assertTrue(control.parse(["--boot", "64"]).boot)
        self.assertTrue(control.parse(["--finish"]).finish)
        self.assertTrue(control.parse(["--check"]).check)
        for args in [["65"], ["--attach"], ["--boot", "--finish"], ["--check", "336"],
                     ["--finish", "112"], ["--after", "prior", "--boot"], ["64"]*24,
                     ["--report", "--finish"], ["--report", "--after", "prior"],
                     ["64", "--report"], ["--report", "--boot"]]:
            with self.subTest(args=args), contextlib.redirect_stderr(io.StringIO()), self.assertRaises(SystemExit):
                control.parse(args)

    def test_mac_report_is_offline_and_does_not_recount_cpu(self):
        a, b = [str(lab.HERE/f"board-13{c}.log") for c in "ab"]
        with patch.object(lab, "live") as hardware, patch.object(lab.vocab, "inputs") as model:
            for paths, total, runs in [([], "86,907,392", 11), ([a, b], "79,006,720", 10),
                                       ([b], "63,205,376", 8)]:
                with contextlib.redirect_stdout(io.StringIO()) as out:
                    control.main(["--report", *paths])
                lines = out.getvalue()
                self.assertIn(total, lines)
                self.assertEqual(lines.count("CPU 4本"), 1)
                self.assertEqual(lines.count("上限"), runs)
                self.assertIn("3.98倍", lines)
                self.assertNotIn("あと", lines)
            for paths in ([a, a], [b, a]):
                with self.assertRaises(ValueError):
                    control.main(["--report", *paths])
            hardware.assert_not_called()
            model.assert_not_called()

    def test_mac_attach_replays_real_wire_without_key_or_weights(self):
        from test_probe import Replay
        import types
        a, b = [lab.HERE/f"board-13{c}.log" for c in "ab"]
        serve = types.SimpleNamespace(HOST=(lab.probe.HOST[0], 24042), NUC=lab.probe.NUC)
        app = Mock()
        serve.listener = Mock(return_value=contextlib.nullcontext(app))
        app.accept.return_value = (Replay(b.read_text(), None), (serve.NUC, 40000))
        with tempfile.TemporaryDirectory() as folder, patch.object(control, "RUNS", Path(folder)), \
                patch.dict(sys.modules, {"serve": serve}), patch.object(lab.vocab, "inputs") as load, \
                contextlib.redirect_stdout(io.StringIO()) as out:
            control.main(["--after", str(a)] + [str(lab.LIMITS[k]) for k in compare.PLAN[2:]])
            load.assert_not_called()
            serve.listener.assert_called_once_with(lab.probe.HOST)
            written, = Path(folder).glob("*.log")
            self.assertEqual(written.read_bytes(), b.read_bytes())
            self.assertIn("63,205,376", out.getvalue())
            self.assertIn("あと14回", out.getvalue())

    def test_first_board_stop_is_not_a_success(self):
        wire = (lab.HERE/"board-12a-stop.log").read_text()
        self.assertEqual(first_stop.check_stop(wire).last, 1)
        with self.assertRaises(ValueError):
            lab.replay(wire)
        for changed in [wire.replace("IGPU STOPSTATE", "IGPU MAP bound=96\nIGPU STOPSTATE"),
                        wire.replace("session-state-changed", "session-mode"), wire[:-1]]:
            with self.assertRaises(ValueError):
                first_stop.check_stop(changed)

    def test_board_reconnect_and_clock(self):
        a, b = [(lab.HERE / f"board-13{x}.log").read_text() for x in "ab"]
        h = compare.pair(a, b)
        self.assertEqual(h.last, 10)
        self.assertEqual([r[1] for r in h.runs], compare.PLAN)
        self.assertEqual(len(h.intervals), 10)
        self.assertEqual([r[-1] for r in h.runs], [0x1001, 0x3003, 0x5005]*3 + [0x1001])
        for old, new in [("id=2 max=24 ready=1", "id=3 max=24 ready=1"),
                         ("ccid=00000080", "ccid=00000200"),
                         ("csb=00003003", "csb=00005005"), ("els_hi=00000060", "els_hi=00000040")]:
            self.assertIn(old, b)
            with self.subTest(old=old), self.assertRaises(ValueError):
                compare.pair(a, b.replace(old, new, 1))

    def test_duplicate_after_delay(self):
        h = lab.replay(mock_connection(0, ["base", "low"]))
        retry = (PREAMBLE + status(2) + "> IGPU NEXT 2 low\nIGPU STOP session-order\n"
                 "DONE igpu\n" + status(2) + "> PING\nPONG\n")
        check_resume.replay_duplicate(retry, h)
        for t in [retry.replace("NEXT 2", "NEXT 3"), retry.replace("session-order", "gpu-error"),
                  retry.replace("id=2", "id=1"), retry + "IGPU OK head\n"]:
            with self.assertRaises(ValueError):
                check_resume.replay_duplicate(t, h)

    def test_board_long_disconnect(self):
        with contextlib.redirect_stdout(io.StringIO()) as out:
            h = standby.verify()
        self.assertEqual((h.last, h.finished, len(h.runs)), (11, False, 11))
        self.assertEqual(out.getvalue(), (lab.HERE/"standby.log").read_text())
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            for name in ["board-13a.log", *standby.FILES]:
                (root/name).write_bytes((lab.HERE/name).read_bytes())
            times = (lab.HERE/"standby-times.tsv").read_text()
            # Shorten the gap to below 31 minutes, leaving valid wire records.
            (root/"standby-times.tsv").write_text(times.replace("23:57:45.", "23:56:45."))
            with self.assertRaisesRegex(ValueError, "insufficient time"):
                standby.verify(root)
            (root/"standby-times.tsv").write_text(times)
            (root/"status-13.log").write_bytes((root/"board-13c.log").read_bytes())
            with self.assertRaisesRegex(ValueError, "different wire log"):
                standby.verify(root)

    def test_once_across_connections_and_wrap(self):
        h = lab.replay(mock_connection(0, ["base", "low"]))
        lab.replay(mock_connection(2, []), h)
        lab.replay(mock_connection(2, ["base", "one", "two"], True), h)
        self.assertEqual((h.last, len(h.runs), h.finished), (5, 5, True))
        with self.assertRaises(ValueError):
            lab.replay(mock_connection(5, ["one"]), h)

    def test_last_slot_and_no_partial_batch(self):
        # Simulate the cap, without consuming the user's remaining hardware slots.
        h = lab.replay(mock_connection(23, ["base"]))
        self.assertEqual((h.last, len(h.runs)), (24, 1))
        lab.replay(mock_connection(24, []), h)
        self.assertFalse(h.finished)
        lab.replay(mock_connection(24, [], finish=True), h)
        self.assertTrue(h.finished)
        for completed, count in [(23, 2), (24, 1)]:
            send, gather = Mock(), Mock()
            client = lab.Session(lab.History(), False, ["base"] * count, False)
            with self.assertRaisesRegex(ValueError, "too many requests"):
                client.open(send, lambda: f"SESSION id={completed} max=24 ready=1", Mock(), gather)
            send.assert_called_once_with("IGPU SESSION")
            gather.assert_not_called()

    def test_out_of_order_and_replayed_state(self):
        first = mock_connection(0, ["base"])
        for start in (0, 2, 3):
            with self.subTest(start=start), self.assertRaises(ValueError):
                lab.replay(mock_connection(start, ["base"]), lab.replay(first))
        for old, new in [("csb=00003003", "csb=00001001"),
                         ("tsc=59907944", "tsc=59907945"),
                         ("00000001c", "00000000c")]:
            second = mock_connection(1, ["one"])
            self.assertIn(old, second)
            with self.subTest(old=old), self.assertRaises(ValueError):
                lab.replay(second.replace(old, new), lab.replay(first))

    def test_warm_failures(self):
        wire = mock_connection(1, ["low"])
        for old, new in [("ready=1", "ready=0"), ("id=2 limit=64", "id=3 limit=64"),
                         ("NEXT 2", "NEXT 1"), ("NEXT 2 low", "NEXT 2 unsafe"),
                         ("reused=1", "reused=0"), ("limit=64", "limit=336"),
                         ("restored=1", "restored=0"), ("unchanged=1", "unchanged=0"),
                         ("pages=480", "pages=384"), ("crc=be348dd9", "crc=be348dd8"),
                         ("status=00018001", "status=00000001"), ("DETACHED", "BYE"),
                         ("head2=00000000", "head2=00003200"), ("ccid=00000000", "ccid=00000001"),
                         ("high=00000000", "high=00000020"), ("IGPU PRIOR", "IGPU MISSING"),
                         ("IGPU TRACE", "SEND head 194510848\nIGPU TRACE")]:
            self.assertIn(old, wire)
            with self.subTest(old=old), self.assertRaises(ValueError):
                lab.replay(wire.replace(old, new, 1))
        for text in [wire+"READY\n", wire[:-1], mock_connection(24, ["one"])]:
            with self.assertRaises(ValueError):
                lab.replay(text)

    def test_bounded_launcher_recovery(self):
        sys.path.insert(0, str(lab.ROOT/"nuc/lanboot"))
        import serve
        app, launch = object(), object()
        for events, n, success in [
            ([[app]], 1, True), ([[launch], [app]], 2, True),
            ([[launch], [launch]], 2, False), ([[launch], []], 2, False),
            ([[]], 1, False), ([[app, launch]], 1, False),
        ]:
            with self.subTest(events=events), \
                    patch.object(serve, "respond") as send, \
                    patch.object(serve, "listener", return_value=contextlib.nullcontext(launch)), \
                    patch.object(serve, "signer", return_value=object()), \
                    patch.object(serve.select, "select", side_effect=[(r, [], []) for r in events]), \
                    contextlib.redirect_stdout(io.StringIO()):
                if success:
                    lab.boot(serve, app, b"image", 20)
                else:
                    with self.assertRaises(ValueError):
                        lab.boot(serve, app, b"image", 20)
                self.assertEqual(send.call_count, n)
                for call in send.call_args_list:
                    self.assertEqual(call.args[3], b"image")


if __name__ == "__main__":
    unittest.main()

"""Offline tests of per-question speculation with scripted Q4 replies."""
from contextlib import closing, nullcontext, redirect_stderr, redirect_stdout
import io
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock, call, patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import channel
import terminal
from test_channel import Fake


class SpecTerminal(unittest.TestCase):
    def generation(self, mode=None, old=0, session=None, emit=None, progress=None):
        new = None if mode is None else terminal.SPEC_MODES.index(mode)
        change = new is not None and new != old
        header = "Q4 PREFIX 1 0 0 0"
        lines = [f"Q4 SPEC {old}"] if mode is not None else []
        lines += [header, "Q4 PREFILL mix4 0 0"]
        if change:
            lines += [f"Q4 SPEC {new}"]
        if session:
            lines += ["Q4 SESSION 1 2", "Q4 SESSION READY"]
        lines += ["Q4 START 5 4", *(f"Q4 INPUT {i}" for i in range(4)),
                  *(f"Q4 TOKEN {i} 0 1 3f800000 00000000" for i in range(4, 8)),
                  "Q4 END 4 0 4", "Q4 DONE"]
        if session:
            lines += ["Q4 SESSION LAST 0 0 0 0 0 short"]
        if change:
            lines += [f"Q4 SPEC {old}"]
        lines += [header, "Q4 PREFILL mix4 0 1", channel.STATE]
        self.sock = Fake(*lines)
        with closing(channel.Channel(self.sock)) as q, \
                patch.object(terminal, "client", return_value=nullcontext(q)), \
                patch.object(q, "hello", return_value=(channel.COUNT, channel.STATE, 1)), \
                patch.object(terminal, "configure", return_value=(2, "mix4")):
            return terminal.generate([123]*5, 4, [b"ok"], emit or (lambda text: None),
                                     spec=mode, session=session, progress=progress)

    def spec_commands(self):
        return [s.decode().strip() for s in self.sock.sent if s.startswith(b"Q4 SPEC")]

    def test_unset_does_not_probe_or_change_mode(self):
        tokens = []
        result, _ = self.generation(emit=tokens.append)
        self.assertEqual(tokens, ["ok"]*4 + [""])
        self.assertEqual(len(result["tokens"]), 4)
        self.assertEqual(self.spec_commands(), [])

    def test_restore_previous_including_diagnostics(self):
        for mode, value in (("off", 0), ("pair", 1), ("auto", 2), ("strict", 3)):
            with self.subTest(mode=mode):
                self.generation(mode, old=5)
                self.assertEqual(self.spec_commands(), ["Q4 SPEC", f"Q4 SPEC {value}", "Q4 SPEC 5"])
                self.generation(mode, old=value)
                self.assertEqual(self.spec_commands(), ["Q4 SPEC"])

    def test_no_command_inside_session_arm(self):
        scope = "a"*32
        result, _ = self.generation("auto", session=(scope, 5, 2))
        commands = [s.decode().strip() for s in self.sock.sent]
        i = commands.index(f"Q4 SESSION USE {scope} 5 2")
        self.assertTrue(commands[i+1].startswith("Q4 ASK "))
        self.assertLess(commands.index("Q4 SPEC 2"), i)
        self.assertLess(commands.index("Q4 SESSION LAST"), commands.index("Q4 SPEC 0"))
        self.assertEqual(result["session"]["reason"], "short")

    def test_drain_before_restoring_on_local_callback_failure(self):
        for name in ("emit", "progress"):
            failed = Mock(side_effect=BrokenPipeError("local output"))
            with self.subTest(callback=name), self.assertRaisesRegex(BrokenPipeError, "local output"):
                self.generation("pair", **{name: failed})
            failed.assert_called_once()
            self.assertEqual(self.spec_commands(), ["Q4 SPEC", "Q4 SPEC 1", "Q4 SPEC 0"])
            self.assertEqual(self.sock.sent[-1], b"VSTATE\n")

    def test_restore_on_exception_and_fail_closed_on_bad_echo(self):
        q = Mock()
        q.ask.side_effect = ["Q4 SPEC 3", "Q4 SPEC 2"]
        with self.assertRaisesRegex(ValueError, "limits"):
            with terminal.question_spec(q, 2, 3):
                raise ValueError("limits")
        self.assertEqual(q.ask.call_args_list, [call("Q4 SPEC 3"), call("Q4 SPEC 2")])
        for replies in (["Q4 SPEC 1", "Q4 SPEC 2"], ["Q4 SPEC 3", "Q4 SPEC 1"]):
            q.ask.side_effect = replies
            with self.assertRaisesRegex(ValueError, "先読み設定"):
                with terminal.question_spec(q, 2, 3):
                    pass

    def test_no_retry_on_connection_failure(self):
        q = Mock()
        q.ask.return_value = "Q4 SPEC 2"
        with self.assertRaises(EOFError):
            with terminal.question_spec(q, 0, 2):
                raise EOFError()
        q.ask.assert_called_once_with("Q4 SPEC 2")

    def test_legacy_or_bad_reply_prevents_configuration(self):
        q = Mock()
        q.hello.return_value = (channel.COUNT, channel.STATE, 1)
        with patch.object(terminal, "client", return_value=nullcontext(q)), \
                patch.object(terminal, "configure") as configure:
            for reply in ("ERROR Q4 command", "Q4 SPEC 6", "Q4 SPEC 01", "Q4 SPEC 1 "):
                q.ask.return_value = reply
                with self.subTest(reply=reply), self.assertRaises(ValueError):
                    terminal.generate([1], 4, [], print, spec="pair")
            configure.assert_not_called()
            q.decode.assert_not_called()

    def test_cli_rejects_incompatible_flags_before_opening_socket(self):
        with patch.object(terminal, "client") as client, patch.object(terminal, "vocabulary") as vocab:
            for opts in (["--threads", "2"], ["--prefill", "off"], ["--prefill", "both4"],
                         ["--baseline"], ["--status"], ["--clear-prefix"]):
                with self.subTest(opts=opts), patch.object(sys, "argv", ["t", "--spec", "pair", *opts]), \
                        redirect_stderr(io.StringIO()), self.assertRaises(SystemExit):
                    terminal.main()
            client.assert_not_called()
            vocab.assert_not_called()

    def test_cli_prompt_and_interactive(self):
        for args in (["hi"], []):
            with patch.object(sys, "argv", ["t", "--spec", "strict", *args]), \
                    patch.object(terminal, "ask") as ask, patch.object(terminal, "vocabulary"), \
                    patch("builtins.input", side_effect=["hi", "/detach"]), redirect_stderr(io.StringIO()):
                terminal.main()
                self.assertEqual(ask.call_count, 1)
                self.assertEqual(ask.call_args.kwargs["spec"], "strict")

    def test_status_checks_all_evaluated_groups_without_setters(self):
        for legacy in (True, False):
            q = Mock()
            q.limits.return_value = channel.MAX_CTX, channel.MAX_OUTPUT
            q.hello.return_value = channel.COUNT, channel.STATE, 1
            q.memory.return_value = dict(model_bytes=channel.TOTAL, free_bytes=2**34)
            replies = ["Q4 SMP 2", "Q4 MODE x-tvfast 4 0", "Q4 PACKED 2585591808 415",
                       "Q4 PREFIX 1 0 0 0", "Q4 PREFILL mix4 1 5"]
            if legacy:
                replies += ["ERROR Q4 command", "Q4 EXPERT LAST 240 880 1",
                            "Q4 MIXER LAST 480 1760 480 1760"]
            else:
                replies += ["Q4 SPEC 0", "Q4 SPEC LAST 2 1 5 3", "Q4 EXPERT LAST 360 1200 1",
                            "Q4 MIXER LAST 720 2400 720 2400"]
            q.ask.side_effect = replies
            output = io.StringIO()
            with patch.object(terminal, "client", return_value=nullcontext(q)), redirect_stdout(output):
                terminal.status()
            self.assertEqual("先読み設定 off" in output.getvalue(), not legacy)
            self.assertEqual("候補5個中3個採択" in output.getvalue(), not legacy)
            queries = [c.args[0] for c in q.ask.call_args_list]
            self.assertEqual([x for x in queries if x.startswith("Q4 SPEC")],
                             ["Q4 SPEC"] if legacy else ["Q4 SPEC", "Q4 SPEC LAST"])

    def test_bad_counters(self):
        q = Mock()
        for bad in ("1 2 7 8", "1 2 6 5", "1 2 7", "01 2 7 0", "1023 0 1023 1"):
            q.ask.return_value = "Q4 SPEC LAST " + bad
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                terminal.spec_counts(q)

    def test_large_32k_counts_include_rejected_positions(self):
        q = Mock()
        # 8,000 input quads plus 500 verification quads with all proposals rejected.
        q.ask.side_effect = [
            "Q4 EXPERT LAST 340000 1360000 3000000",
            "Q4 MIXER LAST 680000 2720000 680000 2720000",
        ]
        lines = terminal.batch_status(q, "x-tvfast", ("mix4", 0, 8000), (0, 500, 1500, 0))
        self.assertEqual(len(lines), 2)


if __name__ == "__main__":
    unittest.main()
